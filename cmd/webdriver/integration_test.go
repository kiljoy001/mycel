package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestIntegration(t *testing.T) {
	// Force cleanup of old binaries
	os.Remove("../mycel/mycel")
	os.Remove("webdriver")

	if out, err := exec.Command("go", "build", "-o", "webdriver", ".").CombinedOutput(); err != nil {
		t.Fatalf("Failed to build webdriver: %v\n%s", err, string(out))
	}
	if out, err := exec.Command("go", "build", "-o", "../mycel/mycel", "../mycel").CombinedOutput(); err != nil {
		t.Fatalf("Failed to build mycel: %v\n%s", err, string(out))
	}

	// Start WebDriver
	port := "4446"
	cmd := exec.Command("./webdriver", "-binary", "../mycel/mycel", "-port", port)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("Failed to start webdriver: %v", err)
	}
	defer func() {
		cmd.Process.Kill()
		cmd.Wait()
	}()
	time.Sleep(2 * time.Second)

	baseUrl := "http://localhost:" + port

	// 1. Status
	resp, err := http.Get(baseUrl + "/status")
	if err != nil {
		t.Fatalf("Status check failed: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("Status code %d", resp.StatusCode)
	}

	// 2. Create Session
	createSession := `{"capabilities": {}}`
	resp, err = http.Post(baseUrl+"/session", "application/json", bytes.NewBufferString(createSession))
	if err != nil {
		t.Fatalf("Create session failed: %v", err)
	}
	var sessionRes map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&sessionRes)
	resp.Body.Close()

	sessionId, ok := sessionRes["sessionId"].(string)
	if !ok {
		val := sessionRes["value"].(map[string]interface{})
		sessionId = val["sessionId"].(string)
	}
	t.Logf("Session ID: %s", sessionId)

	sessUrl := baseUrl + "/session/" + sessionId
	t.Cleanup(func() {
		req, _ := http.NewRequest("DELETE", sessUrl, nil)
		http.DefaultClient.Do(req)
	})

	// 3a. Navigate 1
	navBody := `{"url": "http://google.com"}`
	http.Post(sessUrl+"/url", "application/json", bytes.NewBufferString(navBody))
	time.Sleep(2 * time.Second)

	// 3b. Navigate 2
	navBody2 := `{"url": "http://example.com"}`
	http.Post(sessUrl+"/url", "application/json", bytes.NewBufferString(navBody2))
	time.Sleep(2 * time.Second)

	// 3c. Back
	http.Post(sessUrl+"/back", "application/json", nil)
	time.Sleep(2 * time.Second)

	// 3d. Forward
	http.Post(sessUrl+"/forward", "application/json", nil)
	time.Sleep(2 * time.Second)

	// 4. Get Title
	resp, err = http.Get(sessUrl + "/title")
	if err != nil {
		t.Fatalf("Get title failed: %v", err)
	}
	var titleRes WDResponse
	json.NewDecoder(resp.Body).Decode(&titleRes)
	resp.Body.Close()
	t.Logf("Title: %v", titleRes.Value)

	// 5. Execute Async
	script := `
	var callback = arguments[arguments.length - 1];
	setTimeout(function() {
		callback("async-success");
	}, 100);
	`
	execBody := map[string]interface{}{
		"script": script,
		"args":   []interface{}{},
	}
	eb, _ := json.Marshal(execBody)
	resp, err = http.Post(sessUrl+"/execute/async", "application/json", bytes.NewBuffer(eb))
	if err != nil {
		t.Fatalf("Execute async failed: %v", err)
	}
	var asyncRes WDResponse
	json.NewDecoder(resp.Body).Decode(&asyncRes)
	resp.Body.Close()
	t.Logf("Async Result: %v", asyncRes.Value)

	if resp.StatusCode != 200 {
		t.Errorf("Async script failed with %d", resp.StatusCode)
	}
}

type WDResponse struct {
	Value interface{} `json:"value"`
}
