package style

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func findHTMLNodeByID(n *html.Node, id string) *html.Node {
	if n == nil {
		return nil
	}
	for _, a := range n.Attr {
		if a.Key == "id" && a.Val == id {
			return n
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if r := findHTMLNodeByID(c, id); r != nil {
			return r
		}
	}
	return nil
}

func TestFetchNodeMapExpandsShorthandsInStylesheet(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<html><body><div id="target"></div></body></html>`))
	if err != nil {
		t.Fatalf("parse html: %v", err)
	}
	css := `
#target {
	margin: 1px 2px 3px 4px;
	padding: 5px 6px;
	gap: 7px 9px;
}`
	nm, err := FetchNodeMap(doc, css)
	if err != nil {
		t.Fatalf("FetchNodeMap failed: %v", err)
	}

	target := findHTMLNodeByID(doc, "target")
	if target == nil {
		t.Fatalf("target node not found")
	}
	m, ok := nm[target]
	if !ok {
		t.Fatalf("no style map for target")
	}

	tests := map[string]string{
		"margin-top":     "1px",
		"margin-right":   "2px",
		"margin-bottom":  "3px",
		"margin-left":    "4px",
		"padding-top":    "5px",
		"padding-right":  "6px",
		"padding-bottom": "5px",
		"padding-left":   "6px",
		"row-gap":        "7px",
		"column-gap":     "9px",
	}
	for prop, want := range tests {
		got := m.Declarations[prop].Val
		if got != want {
			t.Fatalf("%s: got %q want %q", prop, got, want)
		}
	}
}

func TestFetchNodeMapBackgroundLayerSplitAndColor(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<html><body><div id="target"></div></body></html>`))
	if err != nil {
		t.Fatalf("parse html: %v", err)
	}
	css := `
#target {
	background: linear-gradient(rgb(1,2,3), rgb(4,5,6)), url("a,b.png"), #112233;
}`
	nm, err := FetchNodeMap(doc, css)
	if err != nil {
		t.Fatalf("FetchNodeMap failed: %v", err)
	}

	target := findHTMLNodeByID(doc, "target")
	if target == nil {
		t.Fatalf("target node not found")
	}
	m := nm[target]
	bgImg := m.Declarations["background-image"].Val
	bgColor := m.Declarations["background-color"].Val

	bgImgNoSpace := strings.ReplaceAll(bgImg, " ", "")
	if !strings.Contains(bgImgNoSpace, `linear-gradient(rgb(1,2,3),rgb(4,5,6))`) {
		t.Fatalf("background-image missing gradient layer: %q", bgImg)
	}
	if !strings.Contains(bgImgNoSpace, `url("a,b.png")`) {
		t.Fatalf("background-image missing url layer with comma: %q", bgImg)
	}
	if bgColor != "#112233" {
		t.Fatalf("background-color: got %q want %q", bgColor, "#112233")
	}
}
