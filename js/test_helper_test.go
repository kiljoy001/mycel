package js

import (
	"strings"
	"testing"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func newExpandedTestJS(t *testing.T) *JS {
	t.Helper()
	doc, err := html.Parse(strings.NewReader("<html><body></body></html>"))
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	nt := nodes.NewNodeTree(doc, style.Map{}, nil, nil)
	js, _, _, err := Start(nil, nt)
	if err != nil {
		t.Fatalf("Start error: %v", err)
	}
	return js
}
