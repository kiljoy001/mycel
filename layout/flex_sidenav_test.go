package layout

import (
	"image"
	"testing"
)

// TestFlexSidenavHeader guards the structure used by iana.org-style headers:
// a row-reverse flex article with a flex-basis:0 main and a fixed-width
// sidenav, sized with calc() over inherited custom properties.
func TestFlexSidenavHeader(t *testing.T) {
	root := nodeTree(t, `<html><body><div id="body"><article id="a" class="hemmed sidenav"><main id="m"><h1 id="h">Example Domains</h1><p id="p">A number of domains such as example.com and more text.</p></main><nav id="sidenav"><ul><li>x</li></ul></nav></article></div></body></html>`, `
		:root {
			--space-md: 25px; --space-lg: 50px;
			--panel-pad: var(--space-md);
			--page-margin: var(--space-lg);
			--nav-width: 250px;
		}
		* { margin: 0; }
		article.hemmed { width: calc(1200px - var(--page-margin) * 2); margin: 0 auto; }
		article.sidenav { display: flex; flex-direction: row-reverse; padding: var(--space-md) var(--space-lg); }
		main { flex-grow: 1; flex-basis: 0; min-width: 0; margin-top: var(--panel-pad); }
		#sidenav { flex-basis: 0; width: var(--nav-width); }
	`)
	LayoutDocument(root, image.Pt(1708, 900))
	for _, id := range []string{"a", "m", "h", "p", "sidenav"} {
		r := byID(t, root, id).Rect()
		if r.Dy() <= 0 {
			t.Errorf("%s has zero height: %v", id, r)
		}
	}
	if got := byID(t, root, "sidenav").Rect().Dx(); got != 250 {
		t.Errorf("sidenav width = %d, want 250", got)
	}
}
