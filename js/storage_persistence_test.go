package js

import (
	"os"
	"strings"
	"testing"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func TestStoragePersistence(t *testing.T) {
	doc := &html.Node{Type: html.DocumentNode}
	nt := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	fetcher := &fetchMock{} // from fetch_test.go

	// Phase 1: Set persistent data
	s1, _, _, err := Start(fetcher, nt)
	if err != nil {
		t.Fatal(err)
	}

	_, err = s1.Runtime.RunString(`
		localStorage.setItem("persistedKey", "persistedValue");
	`)
	if err != nil {
		t.Fatal(err)
	}
	s1.Stop()

	// Phase 2: Start new instance and check
	s2, _, _, err := Start(fetcher, nt)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Stop()

	res, err := s2.Runtime.RunString(`localStorage.getItem("persistedKey")`)
	if err != nil {
		t.Fatal(err)
	}

	if res.String() != "persistedValue" {
		t.Errorf("expected persistedValue, got %v", res.String())
	}

	// Verify encryption on disk
	path := s2.storagePath()
	if path != "" {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("failed to read storage file: %v", err)
		}
		strContent := string(content)
		if !strings.Contains(strContent, "persistedKey") {
			t.Errorf("expected key 'persistedKey' in plaintext on disk, got: %s", strContent)
		}
		if strings.Contains(strContent, "persistedValue") {
			t.Errorf("sensitive value 'persistedValue' leaked as plaintext on disk!")
		}
		if !strings.Contains(strContent, "encrypted:") {
			t.Errorf("expected encrypted: prefix on disk, got: %s", strContent)
		}
		_ = os.Remove(path)
	}
}
