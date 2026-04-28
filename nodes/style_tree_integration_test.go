package nodes

import (
	"strings"
	"testing"

	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func findNodeByID(root *Node, id string) *Node {
	if root == nil {
		return nil
	}
	if root.Attr("id") == id {
		return root
	}
	for _, c := range root.Children {
		if r := findNodeByID(c, id); r != nil {
			return r
		}
	}
	return nil
}

func TestNewNodeTreeIntegratesStylesheetAndInlineCascade(t *testing.T) {
	src := `<html><body><div id="target" style="color:red; margin: 3px 4px;"><span id="child">x</span></div></body></html>`
	doc, err := html.Parse(strings.NewReader(src))
	if err != nil {
		t.Fatalf("parse html: %v", err)
	}

	css := `
#target { color: blue !important; padding: 10px 11px; }
#child { color: inherit; }
`
	nm, err := style.FetchNodeMap(doc, css)
	if err != nil {
		t.Fatalf("FetchNodeMap failed: %v", err)
	}
	root := NewNodeTree(doc, style.Map{}, nm, nil)

	target := findNodeByID(root, "target")
	if target == nil {
		t.Fatalf("target node not found")
	}
	child := findNodeByID(root, "child")
	if child == nil {
		t.Fatalf("child node not found")
	}

	if got := target.Css("color"); got != "blue" && got != "rgb(0 0 255)" {
		t.Fatalf("target color: got %q want %q or %q", got, "blue", "rgb(0 0 255)")
	}
	if got := target.Css("margin-top"); got != "3px" {
		t.Fatalf("target margin-top: got %q want %q", got, "3px")
	}
	if got := target.Css("margin-right"); got != "4px" {
		t.Fatalf("target margin-right: got %q want %q", got, "4px")
	}
	if got := target.Css("padding-top"); got != "10px" {
		t.Fatalf("target padding-top: got %q want %q", got, "10px")
	}
	if got := target.Css("padding-right"); got != "11px" {
		t.Fatalf("target padding-right: got %q want %q", got, "11px")
	}

	// child color: inherit should resolve from parent during style merge
	if got := child.Css("color"); got != "blue" && got != "rgb(0 0 255)" {
		t.Fatalf("child inherited color: got %q want %q or %q", got, "blue", "rgb(0 0 255)")
	}
}

func TestNewNodeTreeCustomPropertyInheritanceAndCalc(t *testing.T) {
	src := `<html><body><div id="p"><span id="c">x</span></div></body></html>`
	doc, err := html.Parse(strings.NewReader(src))
	if err != nil {
		t.Fatalf("parse html: %v", err)
	}
	css := `
#p { --unit: 12px; }
#c { width: calc(var(--unit) * 2); }
`
	nm, err := style.FetchNodeMap(doc, css)
	if err != nil {
		t.Fatalf("FetchNodeMap failed: %v", err)
	}
	root := NewNodeTree(doc, style.Map{}, nm, nil)
	child := findNodeByID(root, "c")
	if child == nil {
		t.Fatalf("child node not found")
	}
	if got := child.Css("width"); got != "24px" {
		t.Fatalf("child width via inherited custom property: got %q want %q", got, "24px")
	}
}

func TestNewNodeTreePercentageWidthDeclarationIsKept(t *testing.T) {
	src := `<html><body><div id="p"><div id="c"></div></div></body></html>`
	doc, err := html.Parse(strings.NewReader(src))
	if err != nil {
		t.Fatalf("parse html: %v", err)
	}
	css := `
#p { width: 240px; }
#c { width: 50%; }
`
	nm, err := style.FetchNodeMap(doc, css)
	if err != nil {
		t.Fatalf("FetchNodeMap failed: %v", err)
	}
	root := NewNodeTree(doc, style.Map{}, nm, nil)
	child := findNodeByID(root, "c")
	if child == nil {
		t.Fatalf("child node not found")
	}
	parent := findNodeByID(root, "p")
	if parent == nil {
		t.Fatalf("parent node not found")
	}
	pw, err := parent.CssPx("width")
	if err != nil {
		t.Fatalf("parent CssPx(width) failed: %v", err)
	}
	if pw != 240 {
		t.Fatalf("parent width mismatch: got %d want %d", pw, 240)
	}
	if got := child.Css("width"); got != "50%" {
		t.Fatalf("child width declaration mismatch: got %q want %q", got, "50%")
	}
}
