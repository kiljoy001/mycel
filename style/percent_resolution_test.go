package style_test

import (
	"strings"
	"testing"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func parseNodeTree(t *testing.T, src string) *nodes.Node {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(src))
	if err != nil {
		t.Fatalf("html parse failed: %v", err)
	}
	nm, err := style.FetchNodeMap(doc, "")
	if err != nil {
		t.Fatalf("FetchNodeMap failed: %v", err)
	}
	return nodes.NewNodeTree(doc, style.Map{}, nm, nil)
}

func queryOne(t *testing.T, root *nodes.Node, sel string) *nodes.Node {
	t.Helper()
	ns, err := root.Query(sel)
	if err != nil {
		t.Fatalf("query %q failed: %v", sel, err)
	}
	if len(ns) == 0 {
		t.Fatalf("query %q returned no nodes", sel)
	}
	return ns[0]
}

func TestPercentWidthResolvesAgainstParent(t *testing.T) {
	root := parseNodeTree(t, `<html><body style="width: 200px;"><div id="x" style="width: 50%;"></div></body></html>`)
	x := queryOne(t, root, "#x")

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("Width() panicked for percent width: %v", r)
		}
	}()

	if got := x.Style().Width(); got != 100 {
		t.Fatalf("expected 100px, got %dpx", got)
	}
}

func TestCalcPercentWidthDoesNotRecurse(t *testing.T) {
	root := parseNodeTree(t, `<html><body style="width: 200px;"><div id="x" style="width: calc(50% + 10px);"></div></body></html>`)
	x := queryOne(t, root, "#x")

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("Width() panicked for calc percent width: %v", r)
		}
	}()

	if got := x.Style().Width(); got != 110 {
		t.Fatalf("expected 110px, got %dpx", got)
	}
}

func TestContainerQueryWidthUnitResolvesAgainstContainer(t *testing.T) {
	root := parseNodeTree(t, `<html><body><div id="container" style="container-type: inline-size; width: 1000px;"><div id="target"></div></div></body></html>`)
	target := queryOne(t, root, "#target")
	cs := target.Style()

	got, _, err := style.ParseLength(&cs, "2cqw")
	if err != nil {
		t.Fatalf("ParseLength failed: %v", err)
	}
	if got != 20 {
		t.Fatalf("expected 2cqw to resolve to 20px, got %v", got)
	}
}
