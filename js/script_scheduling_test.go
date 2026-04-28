package js

import (
	"strings"
	"testing"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func TestScriptsOrderingPrefersSyncThenDeferThenAsync(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`
		<html><body>
			<script>window.__order.push("sync-1")</script>
			<script defer>window.__order.push("defer-1")</script>
			<script async>window.__order.push("async-1")</script>
			<script>window.__order.push("sync-2")</script>
		</body></html>`))
	if err != nil {
		t.Fatalf("parse html: %v", err)
	}
	nt := nodes.NewNodeTree(doc, style.Map{}, nil, nil)
	scripts := Scripts(nt, map[string]string{})
	if len(scripts) != 4 {
		t.Fatalf("expected 4 scripts, got %d", len(scripts))
	}

	got := strings.Join(scripts, "|")
	want := []string{"sync-1", "sync-2", "defer-1", "async-1"}
	for i, marker := range want {
		if !strings.Contains(scripts[i], marker) {
			t.Fatalf("unexpected script order at index %d: got %q (all=%q)", i, scripts[i], got)
		}
	}
}
