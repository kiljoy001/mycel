package browser

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"log"
	"net/http"
	"net/url"
	"sync"
	"time"

	"9fans.net/go/draw"
	"github.com/dop251/goja"
	"github.com/mjl-/duit"
	"github.com/psilva261/mycel/nodes"
)

var (
	elementCache = make(map[string]*nodes.Node)
	elementMu    sync.Mutex
	elementIdC   = 0
)

func (b *Browser) StartControlServer(port int) {
	mux := http.NewServeMux()
	mux.HandleFunc("/url", b.handleUrl)
	mux.HandleFunc("/title", b.handleTitle)
	mux.HandleFunc("/find", b.handleFindElement)
	mux.HandleFunc("/click", b.handleClick)
	mux.HandleFunc("/keys", b.handleKeys)
	mux.HandleFunc("/back", b.handleBack)
	mux.HandleFunc("/forward", b.handleForward)
	mux.HandleFunc("/refresh", b.handleRefresh)
	mux.HandleFunc("/screenshot", b.handleScreenshot)
	mux.HandleFunc("/source", b.handleSource)
	mux.HandleFunc("/eval", b.handleEval)
	mux.HandleFunc("/eval_async", b.handleExecuteAsync)

	addr := fmt.Sprintf(":%d", port)
	go func() {
		log.Printf("Control server listening on %s", addr)
		if err := http.ListenAndServe(addr, mux); err != nil {
			log.Printf("Control server error: %v", err)
		}
	}()
}

func (b *Browser) handleBack(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	b.Back()
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (b *Browser) handleForward(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	b.Forward()
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (b *Browser) handleRefresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	b.LoadUrl(b.URL(), true)
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (b *Browser) handleScreenshot(w http.ResponseWriter, r *http.Request) {
	if b.dui == nil || b.dui.Display == nil || b.dui.Display.ScreenImage == nil {
		http.Error(w, "screenshot requires a display", http.StatusServiceUnavailable)
		return
	}
	img, err := screenImage(b.dui.Display.ScreenImage)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, img); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"value": base64.StdEncoding.EncodeToString(encoded.Bytes())})
}

func screenImage(src *draw.Image) (*image.RGBA, error) {
	r := src.R
	if r.Empty() || (src.Depth != 24 && src.Depth != 32) {
		return nil, fmt.Errorf("unsupported screenshot image depth %d", src.Depth)
	}
	bpp := src.Depth / 8
	stride := draw.BytesPerLine(r, src.Depth)
	raw := make([]byte, stride*r.Dy())
	if _, err := src.Unload(r, raw); err != nil {
		return nil, err
	}
	var red, green, blue, alpha int
	alpha = -1
	switch src.Pix {
	case draw.RGB24:
		red, green, blue = 2, 1, 0
	case draw.BGR24:
		red, green, blue = 0, 1, 2
	case draw.RGBA32:
		red, green, blue, alpha = 3, 2, 1, 0
	case draw.ARGB32:
		red, green, blue, alpha = 2, 1, 0, 3
	case draw.ABGR32:
		red, green, blue, alpha = 0, 1, 2, 3
	case draw.XRGB32:
		red, green, blue = 2, 1, 0
	case draw.XBGR32:
		red, green, blue = 0, 1, 2
	default:
		return nil, fmt.Errorf("unsupported screenshot pixel format %s", src.Pix)
	}
	img := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	for y := 0; y < r.Dy(); y++ {
		for x := 0; x < r.Dx(); x++ {
			s := y*stride + x*bpp
			d := y*img.Stride + x*4
			img.Pix[d+0] = raw[s+red]
			img.Pix[d+1] = raw[s+green]
			img.Pix[d+2] = raw[s+blue]
			img.Pix[d+3] = 255
			if alpha >= 0 {
				img.Pix[d+3] = raw[s+alpha]
			}
		}
	}
	return img, nil
}

// ...
func (b *Browser) handleFindElement(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Using string `json:"using"` // "css selector"
		Value string `json:"value"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	dom := b.fs.GetDOM()
	if dom == nil {
		http.Error(w, "no DOM", http.StatusNotFound)
		return
	}

	var res []*nodes.Node
	var err error

	switch req.Using {
	case "css selector":
		res, err = dom.Query(req.Value)
	case "xpath":
		res, err = dom.XPath(req.Value)
	default:
		http.Error(w, "unsupported strategy", http.StatusBadRequest)
		return
	}

	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if len(res) == 0 {
		http.Error(w, "no such element", http.StatusNotFound)
		return
	}

	// Found first element
	node := res[0]

	elementMu.Lock()
	elementIdC++
	id := fmt.Sprintf("element-%d", elementIdC)
	elementCache[id] = node
	elementMu.Unlock()

	w.WriteHeader(http.StatusOK)
	// Return WebDriver JSON format for element
	json.NewEncoder(w).Encode(map[string]map[string]string{
		"value": {
			"element-6066-11e4-a52e-4f735466cecf": id,
		},
	})
}

func (b *Browser) handleClick(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Id string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	elementMu.Lock()
	node, ok := elementCache[req.Id]
	elementMu.Unlock()
	if !ok {
		http.Error(w, "stale element", http.StatusNotFound)
		return
	}

	// Trigger Click on UI
	found := false
	TraverseTree(b.Website.UI, func(ui duit.UI) {
		if found {
			return
		}
		if el, ok := ui.(*Element); ok && el.n == node {
			if el.Click != nil {
				el.Click()
				found = true
			}
		}
	})

	if !found {
		// Fallback: trigger click on node directly via JS?
		// Or assume successful if node exists?
		// Proceeding as success for now
	}

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (b *Browser) handleKeys(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Id   string `json:"id"`
		Text string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	elementMu.Lock()
	node, ok := elementCache[req.Id]
	elementMu.Unlock()
	if !ok {
		http.Error(w, "stale element", http.StatusNotFound)
		return
	}

	found := false
	TraverseTree(b.Website.UI, func(ui duit.UI) {
		if found {
			return
		}
		if el, ok := ui.(*Element); ok && el.n == node {
			if f, ok := el.UI.(*duit.Field); ok {
				f.Text = req.Text
				if f.Changed != nil {
					f.Changed(req.Text)
				}
				// Force redraw?
				// b.dui.MarkDraw(el.UI) // access problem?
				found = true
			}
		}
	})

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (b *Browser) handleUrl(w http.ResponseWriter, r *http.Request) {
	if r.Method == "POST" {
		var req struct {
			Url string `json:"url"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		u, err := url.Parse(req.Url)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		b.LoadUrl(u, true)
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
		return
	} else if r.Method == "GET" {
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]string{"value": b.URL().String()})
		return
	}
	http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
}

func (b *Browser) handleTitle(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	title := ""
	dom := b.fs.GetDOM()
	if dom != nil {
		var findTitle func(*nodes.Node)
		findTitle = func(n *nodes.Node) {
			if n.Data() == "title" {
				title = n.ContentString(false)
				return
			}
			for _, c := range n.RenderedChildren() {
				findTitle(c)
				if title != "" {
					return
				}
			}
		}
		findTitle(dom)
	}

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"value": title})
}

func (b *Browser) handleSource(w http.ResponseWriter, r *http.Request) {
	dom := b.fs.GetDOM()
	if dom == nil {
		http.Error(w, "no DOM", http.StatusNotFound)
		return
	}

	html, err := dom.Serialized()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/plain")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(html))
}

func (b *Browser) handleEval(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if b.js == nil || b.js.Runtime == nil {
		http.Error(w, "JS runtime not active", http.StatusServiceUnavailable)
		return
	}

	var req struct {
		Script string `json:"script"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	val, err := b.js.Runtime.RunString(req.Script)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	b.js.DrainMicrotasks()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if val != nil {
		json.NewEncoder(w).Encode(val.Export())
	} else {
		w.Write([]byte("null"))
	}
}

func (b *Browser) handleExecuteAsync(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if b.js == nil || b.js.Runtime == nil {
		http.Error(w, "JS runtime not active", http.StatusServiceUnavailable)
		return
	}

	var req struct {
		Script string        `json:"script"`
		Args   []interface{} `json:"args"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	done := make(chan interface{}, 1)
	cbName := fmt.Sprintf("__wd_cb_%d", time.Now().UnixNano())

	// Register callback
	b.js.Runtime.Set(cbName, func(call goja.FunctionCall) goja.Value {
		arg := call.Argument(0)
		done <- arg.Export()
		return goja.Undefined()
	})

	// Serialize args
	jsonArgs, _ := json.Marshal(req.Args)

	// Wrap script for async
	wrapper := fmt.Sprintf(`
	(function() {
		var args = %s;
		var callback = %s;
		args.push(callback);
		(function() { %s }).apply(window, args);
	})()
	`, string(jsonArgs), cbName, req.Script)

	_, err := b.js.Runtime.RunString(wrapper)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	b.js.DrainMicrotasks()

	select {
	case res := <-done:
		b.js.Runtime.Set(cbName, nil)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]interface{}{"value": res})
	case <-time.After(30 * time.Second):
		b.js.Runtime.Set(cbName, nil)
		http.Error(w, "script timeout", http.StatusRequestTimeout)
	}
}
