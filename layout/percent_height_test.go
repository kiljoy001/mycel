package layout

import (
	"image"
	"testing"
)

func TestPercentMinHeightUsesHeightNotWidth(t *testing.T) {
	root := nodeTree(t, `<html><body><p id=p>hi</p></body></html>`, `
		* { margin: 0; }
		html, body { min-height: 100%; }
		p { height: 10px; }
	`)
	LayoutDocument(root, image.Pt(1708, 900))
	body := root.Find("body")
	if body == nil {
		t.Fatal("no body")
	}
	if got := body.Rect().Dy(); got >= 1708 {
		t.Fatalf("body height = %d: percentage min-height resolved against width", got)
	}
}
