package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io/ioutil"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	port     = flag.Int("port", 4444, "port to listen on")
	mycelBin = flag.String("binary", "./mycel", "path to mycel binary")
	sessions = make(map[string]*Session)
	mu       sync.Mutex
	nextPort = 9080
)

type Session struct {
	ID   string
	Port int
	Cmd  *exec.Cmd
}

func main() {
	flag.Parse()

	http.HandleFunc("/status", handleStatus)
	http.HandleFunc("/session", handleSession)
	http.HandleFunc("/session/", handleSessionCommand)

	addr := fmt.Sprintf(":%d", *port)
	log.Printf("WebDriver server listening on %s using binary %s", addr, *mycelBin)
	if err := http.ListenAndServe(addr, nil); err != nil {
		log.Fatalf("ListenAndServe: %v", err)
	}
}

type Response struct {
	Value interface{} `json:"value"`
}

func sendJSON(w http.ResponseWriter, data interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	json.NewEncoder(w).Encode(Response{Value: data})
}

func sendError(w http.ResponseWriter, code int, err string, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"value": map[string]string{
			"error":      err,
			"message":    message,
			"stacktrace": "",
		},
	})
}

func handleStatus(w http.ResponseWriter, r *http.Request) {
	sendJSON(w, map[string]interface{}{
		"ready":   true,
		"message": "Mycel WebDriver Server",
	})
}

func handleSession(w http.ResponseWriter, r *http.Request) {
	if r.Method == "POST" {
		mu.Lock()
		p := nextPort
		nextPort++
		mu.Unlock()

		id := fmt.Sprintf("session-%d-%d", time.Now().UnixNano(), p)

		binPath, _ := filepath.Abs(*mycelBin)
		log.Printf("Spawning %s on port %d", binPath, p)

		cmd := exec.Command(binPath, "-control-port", fmt.Sprintf("%d", p), "-jsinsecure")
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			sendError(w, http.StatusInternalServerError, "session creation failed", err.Error())
			return
		}

		sess := &Session{
			ID:   id,
			Port: p,
			Cmd:  cmd,
		}

		mu.Lock()
		sessions[id] = sess
		mu.Unlock()

		// Give it time to start
		time.Sleep(1 * time.Second)

		sendJSON(w, map[string]interface{}{
			"sessionId": id,
			"capabilities": map[string]interface{}{
				"browserName":    "mycel",
				"browserVersion": "0.1",
			},
		})
		return
	}
	sendError(w, http.StatusMethodNotAllowed, "unknown method", "Method not allowed")
}

func handleSessionCommand(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	parts := strings.Split(strings.TrimPrefix(path, "/session/"), "/")
	if len(parts) == 0 {
		http.NotFound(w, r)
		return
	}
	sessionId := parts[0]

	mu.Lock()
	sess, ok := sessions[sessionId]
	mu.Unlock()

	if !ok {
		sendError(w, http.StatusNotFound, "invalid session id", "Session not found")
		return
	}

	if len(parts) == 1 {
		if r.Method == "DELETE" {
			if sess.Cmd.Process != nil {
				sess.Cmd.Process.Kill()
			}
			mu.Lock()
			delete(sessions, sessionId)
			mu.Unlock()
			sendJSON(w, nil)
			return
		}
	}

	if len(parts) >= 2 {
		cmd := parts[1]
		switch cmd {
		case "url":
			handleUrl(w, r, sess)
		case "back":
			handleSimplePost(w, r, sess, "/back")
		case "forward":
			handleSimplePost(w, r, sess, "/forward")
		case "refresh":
			handleSimplePost(w, r, sess, "/refresh")
		case "screenshot":
			handleScreenshot(w, r, sess)
		case "source":
			handleSource(w, r, sess)
		case "execute":
			if len(parts) >= 3 {
				if parts[2] == "sync" {
					handleExecute(w, r, sess)
					return
				}
				if parts[2] == "async" {
					handleExecuteAsync(w, r, sess)
					return
				}
			}
		case "title":
			handleTitle(w, r, sess)
		case "element":
			if len(parts) == 2 && r.Method == "POST" {
				handleFindElement(w, r, sess)
				return
			}
			if len(parts) >= 4 {
				eid := parts[2]
				action := parts[3]
				if action == "click" {
					handleElementClick(w, r, sess, eid)
					return
				}
				if action == "value" {
					handleElementValue(w, r, sess, eid)
					return
				}
			}
		default:
			sendError(w, http.StatusNotFound, "unknown command", "Command not found")
		}
		return
	}
}

func handleFindElement(w http.ResponseWriter, r *http.Request, sess *Session) {
	controlUrl := fmt.Sprintf("http://localhost:%d", sess.Port)

	// Relay body
	resp, err := http.Post(controlUrl+"/find", "application/json", r.Body)
	if err != nil {
		sendError(w, http.StatusInternalServerError, "unknown error", err.Error())
		return
	}
	defer resp.Body.Close()

	val, _ := ioutil.ReadAll(resp.Body)
	// The control server returns standard WebDriver JSON for element, so pass through
	// But we need to wrap it? my control server returns: {"value": {"element...": "id"}}
	// So usually that's exactly what we want.

	// However, if control server returns error, we should pass it.
	if resp.StatusCode != http.StatusOK {
		w.WriteHeader(resp.StatusCode)
	} else {
		w.WriteHeader(http.StatusOK)
	}
	w.Write(val)
}

func handleElementClick(w http.ResponseWriter, r *http.Request, sess *Session, eid string) {
	controlUrl := fmt.Sprintf("http://localhost:%d", sess.Port)

	payload, _ := json.Marshal(map[string]string{"id": eid})
	resp, err := http.Post(controlUrl+"/click", "application/json", bytes.NewBuffer(payload))
	if err != nil {
		sendError(w, http.StatusInternalServerError, "unknown error", err.Error())
		return
	}
	defer resp.Body.Close()

	// Check status
	if resp.StatusCode != http.StatusOK {
		// pass through?
	}

	sendJSON(w, nil)
}

func handleElementValue(w http.ResponseWriter, r *http.Request, sess *Session, eid string) {
	controlUrl := fmt.Sprintf("http://localhost:%d", sess.Port)

	// W3C spec says "value" array of strings. `selenium` often sends "text".
	// Let's decode to map to be safe
	var raw map[string]interface{}
	json.NewDecoder(r.Body).Decode(&raw)

	// reconstruct text
	text := ""
	if t, ok := raw["text"].(string); ok {
		text = t
	} else if v, ok := raw["value"].([]interface{}); ok {
		for _, item := range v {
			if s, ok := item.(string); ok {
				text += s
			}
		}
	}

	payload, _ := json.Marshal(map[string]string{
		"id":   eid,
		"text": text,
	})

	resp, err := http.Post(controlUrl+"/keys", "application/json", bytes.NewBuffer(payload))
	if err != nil {
		sendError(w, http.StatusInternalServerError, "unknown error", err.Error())
		return
	}
	defer resp.Body.Close()

	sendJSON(w, nil)
}

func handleExecute(w http.ResponseWriter, r *http.Request, sess *Session) {
	controlUrl := fmt.Sprintf("http://localhost:%d", sess.Port)

	if r.Method == "POST" {
		var req struct {
			Script string        `json:"script"`
			Args   []interface{} `json:"args"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			sendError(w, http.StatusBadRequest, "invalid argument", err.Error())
			return
		}

		payload, _ := json.Marshal(map[string]string{"script": req.Script})
		resp, err := http.Post(controlUrl+"/eval", "application/json", bytes.NewBuffer(payload))
		if err != nil {
			sendError(w, http.StatusInternalServerError, "unknown error", err.Error())
			return
		}
		defer resp.Body.Close()

		var val interface{}
		json.NewDecoder(resp.Body).Decode(&val)

		sendJSON(w, val)
		return
	}
	sendError(w, http.StatusMethodNotAllowed, "unknown method", "Method not allowed")
}

func handleUrl(w http.ResponseWriter, r *http.Request, sess *Session) {
	controlUrl := fmt.Sprintf("http://localhost:%d", sess.Port)

	if r.Method == "POST" {
		var req struct {
			Url string `json:"url"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			sendError(w, http.StatusBadRequest, "invalid argument", err.Error())
			return
		}

		payload, _ := json.Marshal(req)
		resp, err := http.Post(controlUrl+"/url", "application/json", bytes.NewBuffer(payload))
		if err != nil {
			sendError(w, http.StatusInternalServerError, "unknown error", err.Error())
			return
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			sendError(w, http.StatusInternalServerError, "unknown error", "Control server error")
			return
		}

		sendJSON(w, nil)
		return
	} else if r.Method == "GET" {
		resp, err := http.Get(controlUrl + "/url")
		if err != nil {
			sendError(w, http.StatusInternalServerError, "unknown error", err.Error())
			return
		}
		defer resp.Body.Close()

		var res map[string]string
		if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
			sendError(w, http.StatusInternalServerError, "decode error", err.Error())
			return
		}
		sendJSON(w, res["value"])
		return
	}
	sendError(w, http.StatusMethodNotAllowed, "unknown method", "Method not allowed")
}

func handleTitle(w http.ResponseWriter, r *http.Request, sess *Session) {
	controlUrl := fmt.Sprintf("http://localhost:%d", sess.Port)

	resp, err := http.Get(controlUrl + "/title")
	if err != nil {
		sendError(w, http.StatusInternalServerError, "unknown error", err.Error())
		return
	}
	defer resp.Body.Close()

	var res map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		sendError(w, http.StatusInternalServerError, "decode error", err.Error())
		return
	}
	sendJSON(w, res["value"])
}

func handleSource(w http.ResponseWriter, r *http.Request, sess *Session) {
	controlUrl := fmt.Sprintf("http://localhost:%d", sess.Port)

	resp, err := http.Get(controlUrl + "/source")
	if err != nil {
		sendError(w, http.StatusInternalServerError, "unknown error", err.Error())
		return
	}
	defer resp.Body.Close()

	body, err := ioutil.ReadAll(resp.Body)
	if err != nil {
		sendError(w, http.StatusInternalServerError, "unknown error", err.Error())
		return
	}

	sendJSON(w, string(body))
}

func handleSimplePost(w http.ResponseWriter, r *http.Request, sess *Session, endpoint string) {
	controlUrl := fmt.Sprintf("http://localhost:%d", sess.Port)

	if r.Method != "POST" {
		sendError(w, http.StatusMethodNotAllowed, "unknown method", "Method not allowed")
		return
	}

	resp, err := http.Post(controlUrl+endpoint, "application/json", nil)
	if err != nil {
		sendError(w, http.StatusInternalServerError, "unknown error", err.Error())
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		sendError(w, http.StatusInternalServerError, "unknown error", "Control server error")
		return
	}

	sendJSON(w, nil)
}

func handleScreenshot(w http.ResponseWriter, r *http.Request, sess *Session) {
	controlUrl := fmt.Sprintf("http://localhost:%d", sess.Port)

	if r.Method != "GET" {
		sendError(w, http.StatusMethodNotAllowed, "unknown method", "Method not allowed")
		return
	}

	resp, err := http.Get(controlUrl + "/screenshot")
	if err != nil {
		sendError(w, http.StatusInternalServerError, "unknown error", err.Error())
		return
	}
	defer resp.Body.Close()

	var res map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		sendError(w, http.StatusInternalServerError, "decode error", err.Error())
		return
	}
	sendJSON(w, res["value"])
}

func handleExecuteAsync(w http.ResponseWriter, r *http.Request, sess *Session) {
	controlUrl := fmt.Sprintf("http://localhost:%d", sess.Port)

	if r.Method == "POST" {
		var req struct {
			Script string        `json:"script"`
			Args   []interface{} `json:"args"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			sendError(w, http.StatusBadRequest, "invalid argument", err.Error())
			return
		}

		payload, _ := json.Marshal(map[string]interface{}{"script": req.Script, "args": req.Args})
		resp, err := http.Post(controlUrl+"/eval_async", "application/json", bytes.NewBuffer(payload))
		if err != nil {
			sendError(w, http.StatusInternalServerError, "unknown error", err.Error())
			return
		}
		defer resp.Body.Close()

		var val interface{}
		json.NewDecoder(resp.Body).Decode(&val)

		if resp.StatusCode != http.StatusOK {
			w.WriteHeader(resp.StatusCode)
		} else {
			sendJSON(w, val)
		}
		return
	}
	sendError(w, http.StatusMethodNotAllowed, "unknown method", "Method not allowed")
}
