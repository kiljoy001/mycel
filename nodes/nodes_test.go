package nodes

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func TestFilterText(t *testing.T) {
	in := "eben­falls"
	exp := "ebenfalls"
	if out := filterText(in); out != exp {
		t.Fatalf("%+v", out)
	}
}

func TestQueryRef(t *testing.T) {
	buf := strings.NewReader(`
	<html>
		<body>
			<p>
				<b>bold stuff</b>
				<i>italic stuff</i>
				<a>link</a>
			</p>
		</body>
	</html>`)
	doc, err := html.Parse(buf)
	if err != nil {
		t.Fatalf("%v", err)
	}
	nt := NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	pList, err := nt.Query("p")
	if err != nil || len(pList) == 0 {
		t.Fatalf("p not found")
	}
	p := pList[0]
	aList, err := p.Query("a")
	if err != nil || len(aList) == 0 {
		t.Fatalf("a not found")
	}
	a := aList[0]
	if q := a.QueryRef(); q != "p:nth-child(1) > a:nth-child(3)" {
		t.Fatalf("%v", q)
	}
}

func TestQueryRef2(t *testing.T) {
	buf := strings.NewReader(`
	<html>
    <body>
        <header>
            <div class="header-left">
            </div>
            <div class="header-right">
            </div>
            <div class="hamburger-menu active">
                <ul>
                </ul>
                <a href="#" class="close">Close</a>
            </div>
        </header>
    </body>
	</html>`)
	doc, err := html.Parse(buf)
	if err != nil {
		t.Fatalf("%v", err)
	}
	nt := NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	headerList, err := nt.Query("header")
	if err != nil || len(headerList) == 0 {
		t.Fatalf("header not found")
	}
	header := headerList[0]
	divList, err := header.Query(".hamburger-menu")
	if err != nil || len(divList) == 0 {
		t.Fatalf("div not found")
	}
	div3 := divList[0]
	aList, err := div3.Query("a")
	if err != nil || len(aList) == 0 {
		t.Fatalf("a not found")
	}
	a := aList[0]
	if q := a.QueryRef(); q != "header:nth-child(1) > div:nth-child(3) > a:nth-child(2)" {
		t.Fatalf("%v", q)
	}
}

func TestSetText(t *testing.T) {
	buf := strings.NewReader("<textarea>initial</textarea>")
	doc, err := html.Parse(buf)
	if err != nil {
		t.Fatalf("%v", err)
	}
	n := NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	if s := n.ContentString(false); s != "initial" {
		t.Fatalf("%s", s)
	}
	n.SetText("123")
	if s := n.ContentString(false); s != "123" {
		t.Fatalf("%s", s)
	}
}

func TestNewNodeTree(t *testing.T) {
	buf := strings.NewReader(`
	<html>
		<body style="width: 900px; height: 700px; font-size: 12px;">
			<p>
				<b style="height: 100px;">bold stuff</b>
			</p>
		</body>
	</html>`)
	doc, err := html.Parse(buf)
	if err != nil {
		t.Fatalf("%v", err)
	}
	n := NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	body := n.Find("body")
	bodyW := body.Map.Css("width")
	bodyH := body.Map.Css("height")
	bodyF := body.Map.Css("font-size")
	if bodyW != "900px" || bodyH != "700px" || bodyF != "12px" {
		t.Fatalf("<%v> w=%v h=%v f=%v", body.Data(), bodyW, bodyH, bodyF)
	}
	b := n.Find("b")
	bW := b.Map.Css("width")
	bH := b.Map.Css("height")
	bF := b.Map.Css("font-size")
	if bW != "" || bH != "100px" /* || bF != "12px"*/ {
		t.Fatalf("<%v> w=%v h=%v f=%v", b.Data(), bW, bH, bF)
	}
	text := b.Children[0]
	textF := text.Map.Css("font-size")
	if textF != "12px" || text.Text != "bold stuff" {
		t.Fatalf("%+v", text)
	}
}

func TestJsonCycles(t *testing.T) {
	buf := strings.NewReader(`
	<html>
		<body style="width: 900px; height: 700px; font-size: 12px;">
			<p>
				<b style="height: 100px;">bold stuff</b>
			</p>
		</body>
	</html>`)
	doc, err := html.Parse(buf)
	if err != nil {
		t.Fatalf("%v", err)
	}
	n := NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	body := n.Find("body")
	_ = body

	b := bytes.NewBufferString("")
	enc := json.NewEncoder(b)
	if err := enc.Encode(n); err != nil {
		t.Fatalf("%+v", err)
	}
}

func TestContainingBlock(t *testing.T) {
	tests := map[string]string{
		"body": `
			<html>
				<body>
					<div>
						<a style="position: absolute;">link</a>
					</div>
				</body>
			</html>
		`,
		"div": `
			<html>
				<body>
					<div style="position: relative;">
						<a style="position: absolute;">link</a>
					</div>
				</body>
			</html>
		`,
		"main": `
			<html>
				<body>
					<main style="position: relative;">
						<article>
							<a style="position: absolute;">link</a>
						</article>
					</main>
				</body>
			</html>
		`,
	}
	for cbTag, htm := range tests {
		doc, err := html.Parse(strings.NewReader(htm))
		if err != nil {
			t.Fatalf("%v", err)
		}
		nt := NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
		cb := nt.Find(cbTag)
		a := nt.Find("a")
		if a.CB() != cb {
			t.Fail()
		}
	}
}

func TestCBItems(t *testing.T) {
	tests := map[string]map[string][]string{
		`
			<html>
				<body>
					<div>
						<a style="position: absolute;">link</a>
					</div>
				</body>
			</html>
		`: {
			"body": {"a", "div"},
			"div":  {},
			"a":    {"link"},
		},
		`
			<html>
				<body>
					<div style="position: relative;">
						<a style="position: absolute;">link</a>
					</div>
				</body>
			</html>
		`: {
			"body": {"div"},
			"div":  {"a"},
			"a":    {"link"},
		},
		`
			<html>
				<body>
					<main style="position: relative;">
						<article>
							<a style="position: absolute;">link</a>
						</article>
					</main>
				</body>
			</html>
		`: {
			"body":    {"main"},
			"main":    {"a", "article"},
			"article": {},
			"a":       {"link"},
		},
	}
	for htm, m := range tests {
		doc, err := html.Parse(strings.NewReader(htm))
		if err != nil {
			t.Fatalf("%v", err)
		}
		nt := NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
		for from, tos := range m {
			t.Logf("from: %v", from)
			f := nt.Find(from)
			cbis := f.CBItems()
			if len(cbis) != len(tos) {
				t.Errorf("len(cbis)=%+v", cbis)
			} else {
				t.Logf("lengths match")
			}
			for i, cbi := range cbis {
				t.Logf("%+v %v", cbi.Data(), cbi.Type())
				if strings.TrimSpace(cbi.Data()) != tos[i] {
					t.Fail()
				}
			}
		}
	}
}

func TestContains(t *testing.T) {
	buf := strings.NewReader(`
	<html>
		<body>
			<div>
				<p><span>text</span></p>
			</div>
		</body>
	</html>`)
	doc, _ := html.Parse(buf)
	nt := NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	body := nt.Find("body")
	div := nt.Find("div")
	span := nt.Find("span")
	text := span.Children[0]

	if !body.Contains(div) {
		t.Error("body should contain div")
	}
	if !body.Contains(text) {
		t.Error("body should contain text")
	}
	if !div.Contains(span) {
		t.Error("div should contain span")
	}
	if !span.Contains(span) {
		t.Error("span should contain itself")
	}
	if div.Contains(body) {
		t.Error("div should not contain body")
	}
}

func TestCompareDocumentPosition(t *testing.T) {
	buf := strings.NewReader(`
	<html>
		<body>
			<div id="d1"><p id="p1"></p></div>
			<div id="d2"></div>
		</body>
	</html>`)
	doc, _ := html.Parse(buf)
	nt := NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	d1 := nt.Find("div") // first div
	p1 := nt.Find("p")
	d2 := nt.FindAll("div")[1]

	// d1 vs p1: d1 contains p1, p1 is following d1
	if res := d1.CompareDocumentPosition(p1); res != (DOCUMENT_POSITION_CONTAINED_BY | DOCUMENT_POSITION_FOLLOWING) {
		t.Errorf("d1 vs p1: expected %d, got %d", DOCUMENT_POSITION_CONTAINED_BY|DOCUMENT_POSITION_FOLLOWING, res)
	}

	// p1 vs d1: p1 is contained by d1, d1 is preceding p1
	if res := p1.CompareDocumentPosition(d1); res != (DOCUMENT_POSITION_CONTAINS | DOCUMENT_POSITION_PRECEDING) {
		t.Errorf("p1 vs d1: expected %d, got %d", DOCUMENT_POSITION_CONTAINS|DOCUMENT_POSITION_PRECEDING, res)
	}

	// d1 vs d2: d1 is preceding d2
	if res := d1.CompareDocumentPosition(d2); res != DOCUMENT_POSITION_FOLLOWING {
		t.Errorf("d1 vs d2: expected %d, got %d", DOCUMENT_POSITION_FOLLOWING, res)
	}

	// d2 vs d1: d2 is following d1
	if res := d2.CompareDocumentPosition(d1); res != DOCUMENT_POSITION_PRECEDING {
		t.Errorf("d2 vs d1: expected %d, got %d", DOCUMENT_POSITION_PRECEDING, res)
	}

	if res := d1.CompareDocumentPosition(d1); res != 0 {
		t.Errorf("d1 vs d1: expected 0, got %d", res)
	}
}

func TestInsertBefore(t *testing.T) {
	buf := strings.NewReader(`
	<html>
		<body>
			<div id="parent"><p id="p1">p1</p><p id="p2">p2</p></div>
		</body>
	</html>`)
	doc, err := html.Parse(buf)
	if err != nil {
		t.Fatalf("%v", err)
	}
	nt := NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	parent := nt.Find("div")
	p1 := nt.Find("p") // first p
	p2 := nt.FindAll("p")[1]

	// Create a new element node
	newElem := &Node{
		DomSubtree: &html.Node{
			Type: html.ElementNode,
			Data: "span",
		},
	}
	// Insert new element before p2
	parent.InsertBefore(newElem, p2)

	if len(parent.Children) != 3 {
		t.Fatalf("expected 3 children, got %d", len(parent.Children))
	}
	if parent.Children[0] != p1 || parent.Children[1] != newElem || parent.Children[2] != p2 {
		t.Errorf("wrong child order after InsertBefore")
	}

	// Insert DocumentFragment
	fragment := &Node{
		DomSubtree: &html.Node{
			Type: html.NodeType(11),
		},
	}
	fragChild1 := &Node{
		DomSubtree: &html.Node{
			Type: html.ElementNode,
			Data: "i",
		},
	}
	fragChild2 := &Node{
		DomSubtree: &html.Node{
			Type: html.ElementNode,
			Data: "b",
		},
	}
	fragment.AppendChild(fragChild1)
	fragment.AppendChild(fragChild2)

	parent.InsertBefore(fragment, p1)

	if len(parent.Children) != 5 {
		t.Fatalf("expected 5 children, got %d", len(parent.Children))
	}
	if parent.Children[0] != fragChild1 || parent.Children[1] != fragChild2 || parent.Children[2] != p1 {
		t.Errorf("wrong child order after inserting DocumentFragment")
	}
}

func TestRenderedChildrenShadowAndSlots(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<html><body><div id="host"><span id="light">light</span></div></body></html>`))
	if err != nil {
		t.Fatal(err)
	}
	root := NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	var host *Node
	root.Traverse(func(_ int, n *Node) {
		if n.Attr("id") == "host" {
			host = n
		}
	})
	if host == nil {
		t.Fatal("host not found")
	}
	sr := &Node{
		DomSubtree: &html.Node{Type: html.NodeType(11), Data: "#shadow-root"},
		ShadowHost: host,
	}
	host.ShadowRootNode = sr
	shadowDiv := &Node{DomSubtree: &html.Node{Type: html.ElementNode, Data: "div"}}
	slot := &Node{DomSubtree: &html.Node{Type: html.ElementNode, Data: "slot"}}
	sr.AppendChild(shadowDiv)
	sr.AppendChild(slot)

	rendered := host.RenderedChildren()
	if len(rendered) != 2 || rendered[0] != shadowDiv {
		t.Fatalf("expected shadow div followed by slotted light child, got %d children", len(rendered))
	}
	if rendered[1].Attr("id") != "light" {
		t.Fatalf("expected slotted light child, got %q", rendered[1].Attr("id"))
	}

	// With no assignment the slot's fallback children are rendered.
	host.Children = nil
	fallback := &Node{DomSubtree: &html.Node{Type: html.TextNode, Data: "fallback"}}
	fallback.Text = "fallback"
	slot.AppendChild(fallback)
	rendered = host.RenderedChildren()
	if len(rendered) != 2 || rendered[1] != fallback {
		t.Fatalf("expected fallback text node, got %d children", len(rendered))
	}
}

func TestRemWithSyntheticRoot(t *testing.T) {
	buf := strings.NewReader(`<body style="width: 1rem; font-size: 20px;"><p style="width: 2rem">x</p></body>`)
	doc, err := html.Parse(buf)
	if err != nil {
		t.Fatalf("%v", err)
	}
	var body *html.Node
	var find func(*html.Node)
	find = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "body" {
			body = n
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			find(c)
		}
	}
	find(doc)
	if body == nil {
		t.Fatal("no body")
	}

	// NewNodeTree is rooted at <body> with a synthetic wrapper node, so
	// rem resolution has to cope with a root that has no DOM element.
	nt := NewNodeTree(body, style.Map{}, make(map[*html.Node]style.Map), &Node{})
	if w := nt.Style().Width(); w <= 0 {
		t.Fatalf("body width: %v", w)
	}
	ps, err := nt.Query("p")
	if err != nil || len(ps) == 0 {
		t.Fatalf("p not found: %v", err)
	}
	if w := ps[0].Style().Width(); w <= 0 {
		t.Fatalf("p width: %v", w)
	}
}

func TestAttrWithoutDomNode(t *testing.T) {
	n := &Node{}
	if got := n.Attr("style"); got != "" {
		t.Fatalf("attr: %q", got)
	}
}
