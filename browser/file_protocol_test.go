package browser

import (
	"context"
	"io/ioutil"
	"net/url"
	"os"
	"testing"
)

func TestFileProtocol(t *testing.T) {
	// Create a temporary HTML file
	tmpfile, err := ioutil.TempFile("", "test*.html")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(tmpfile.Name())

	htmlContent := `<!DOCTYPE html>
<html>
<head><title>Test</title></head>
<body>
<div class="test" style="text-align: center;">
	This should be centered
</div>
</body>
</html>`

	if _, err := tmpfile.Write([]byte(htmlContent)); err != nil {
		t.Fatal(err)
	}
	tmpfile.Close()

	// Create browser instance
	b := &Browser{
		ctx: context.Background(),
	}

	// Parse file URL
	fileURL, err := url.Parse("file://" + tmpfile.Name())
	if err != nil {
		t.Fatal(err)
	}

	// Fetch the file
	buf, contentType, status, statusText, err := b.Fetch("GET", fileURL, nil, nil)
	if err != nil {
		t.Fatalf("Fetch failed: %v", err)
	}

	// Verify response
	if status != 200 {
		t.Errorf("Expected status 200, got %d %s", status, statusText)
	}

	if !contentType.IsHTML() {
		t.Errorf("Expected HTML content type, got %v", contentType.MediaType)
	}

	if string(buf) != htmlContent {
		t.Errorf("Content mismatch:\nExpected: %s\nGot: %s", htmlContent, string(buf))
	}

	t.Logf("Successfully loaded file:// URL: %s", fileURL)
	t.Logf("Status: %d %s", status, statusText)
	t.Logf("Content-Type: %s", contentType.MediaType)
	t.Logf("Content length: %d bytes", len(buf))
}

func TestFileProtocolCSS(t *testing.T) {
	// Create a temporary CSS file
	tmpfile, err := ioutil.TempFile("", "test*.css")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(tmpfile.Name())

	cssContent := `.test { text-align: center; }`

	if _, err := tmpfile.Write([]byte(cssContent)); err != nil {
		t.Fatal(err)
	}
	tmpfile.Close()

	// Create browser instance
	b := &Browser{
		ctx: context.Background(),
	}

	// Parse file URL
	fileURL, err := url.Parse("file://" + tmpfile.Name())
	if err != nil {
		t.Fatal(err)
	}

	// Fetch the file
	buf, contentType, status, statusText, err := b.Fetch("GET", fileURL, nil, nil)
	if err != nil {
		t.Fatalf("Fetch failed: %v", err)
	}

	// Verify response
	if status != 200 {
		t.Errorf("Expected status 200, got %d %s", status, statusText)
	}

	if !contentType.IsCSS() {
		t.Errorf("Expected CSS content type, got %v", contentType.MediaType)
	}

	if string(buf) != cssContent {
		t.Errorf("Content mismatch:\nExpected: %s\nGot: %s", cssContent, string(buf))
	}

	t.Logf("Successfully loaded CSS file:// URL: %s", fileURL)
}

func TestFileProtocolNotFound(t *testing.T) {
	b := &Browser{
		ctx: context.Background(),
	}

	fileURL, err := url.Parse("file:///tmp/this_file_does_not_exist_12345.html")
	if err != nil {
		t.Fatal(err)
	}

	_, _, status, statusText, err := b.Fetch("GET", fileURL, nil, nil)

	if err == nil {
		t.Error("Expected error for missing file, got nil")
	}

	if status != 404 {
		t.Errorf("Expected status 404, got %d %s", status, statusText)
	}

	t.Logf("Correctly returned 404 for missing file")
}

func TestFileProtocolMethodNotAllowed(t *testing.T) {
	tmpfile, err := ioutil.TempFile("", "test*.html")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(tmpfile.Name())
	tmpfile.Close()

	b := &Browser{
		ctx: context.Background(),
	}

	fileURL, err := url.Parse("file://" + tmpfile.Name())
	if err != nil {
		t.Fatal(err)
	}

	_, _, status, statusText, err := b.Fetch("POST", fileURL, nil, nil)

	if err == nil {
		t.Error("Expected error for POST method, got nil")
	}

	if status != 405 {
		t.Errorf("Expected status 405, got %d %s", status, statusText)
	}

	t.Logf("Correctly returned 405 for POST method")
}
