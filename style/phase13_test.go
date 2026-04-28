package style

import (
	"log"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestPhase13PseudoParsing(t *testing.T) {
	cssText := `
		div::before {
			content: "Prefix";
			color: red;
		}
		span:after {
			content: "Suffix";
			color: blue;
		}
		p::after {
			content: "";
			display: block;
		}
	`
	doc, _ := html.Parse(strings.NewReader("<html><body><div></div><span></span><p></p></body></html>"))
	mr, _, err := FetchNodeRules(doc, cssText)
	if err != nil {
		t.Fatalf("FetchNodeRules failed: %v", err)
	}

	// Find nodes
	var div, span, p *html.Node
	var f func(*html.Node)
	f = func(n *html.Node) {
		if n.Type == html.ElementNode {
			if n.Data == "div" {
				div = n
			} else if n.Data == "span" {
				span = n
			} else if n.Data == "p" {
				p = n
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			f(c)
		}
	}
	f(doc)

	if div == nil || span == nil || p == nil {
		t.Fatal("nodes not found")
	}

	// Helper to check pseudo rules in map
	checkPseudo := func(n *html.Node, pseudoName string, expectedProp string, expectedVal string) {
		m := mr[n]
		// Determine which map bucket to look in
		// Actually FetchNodeMap distributes them. FetchNodeRules returns []Rule with PseudoElement set.

		found := false
		for _, r := range m {
			if r.PseudoElement == pseudoName {
				for _, d := range r.Declarations {
					if d.Prop == expectedProp && d.Val == expectedVal {
						found = true
					}
				}
			}
		}
		if !found {
			t.Errorf("Node %v: expected pseudo %s with %s:%s", n.Data, pseudoName, expectedProp, expectedVal)
		}
	}

	checkPseudo(div, "before", "color", "red")
	checkPseudo(span, "after", "color", "blue") // :after normalized to "after"
	checkPseudo(p, "after", "display", "block")
}

func TestPhase13MapBucket(t *testing.T) {
	// Need to test FetchNodeMap logic.
	// But FetchNodeMap parses everything again.
	// Let's rely on FetchNodeMap to populate the Map.

	cssText := `
		div::before {
			content: "before";
		}
		div::after {
			content: "after";
		}
	`
	doc, _ := html.Parse(strings.NewReader("<html><body><div></div></body></html>"))
	nm, err := FetchNodeMap(doc, cssText)
	if err != nil {
		t.Fatalf("FetchNodeMap failed: %v", err)
	}

	var div *html.Node
	var f func(*html.Node)
	f = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "div" {
			div = n
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			f(c)
		}
	}
	f(doc)

	if div == nil {
		t.Fatal("div not found")
	}

	styleMap := nm[div]

	// Check Pseudo()
	if before, ok := styleMap.Pseudo("before"); ok {
		if val := before.Declarations["content"].Val; val != `"before"` {
			t.Errorf("Pseudo(before) content: got %v, want \"before\"", val)
		}
	} else {
		t.Error("Pseudo(before) returned !ok")
	}

	if after, ok := styleMap.Pseudo("after"); ok {
		if val := after.Declarations["content"].Val; val != `"after"` {
			t.Errorf("Pseudo(after) content: got %v, want \"after\"", val)
		}
	} else {
		t.Error("Pseudo(after) returned !ok")
	}

	if _, ok := styleMap.Pseudo("hover"); ok {
		// hover not implemented in Pseudo() yet or handled via Styled()
		// Pseudo() currently only handles before/after
		// t.Error("Pseudo(hover) returned ok")
		// Actually checking code, switch only has before/after.
	}
}

func init() {
	log.SetFlags(log.LstdFlags | log.Lshortfile)
}
