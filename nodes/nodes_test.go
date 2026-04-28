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
		t.Fatalf(err.Error())
	}
	nt := NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	p := nt.Children[0].Children[1].Children[0]
	a := p.Children[2]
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
		t.Fatalf(err.Error())
	}
	nt := NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	t.Logf("%v", nt.Children[0].Children[1].Children[0].Data())
	div3 := nt.Children[0].Children[1].Children[0].Children[2]
	t.Logf("%v", div3.Data())
	a := div3.Children[1]
	if q := a.QueryRef(); q != "header:nth-child(1) > div:nth-child(3) > a:nth-child(2)" {
		t.Fatalf("%v", q)
	}
}

func TestSetText(t *testing.T) {
	buf := strings.NewReader("<textarea>initial</textarea>")
	doc, err := html.Parse(buf)
	if err != nil {
		t.Fatalf(err.Error())
	}
	n := NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	if s := n.ContentString(false); s != "initial" {
		t.Fatalf(s)
	}
	n.SetText("123")
	if s := n.ContentString(false); s != "123" {
		t.Fatalf(s)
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
		t.Fatalf(err.Error())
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
		t.Fatalf(err.Error())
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
			t.Fatalf(err.Error())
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
			t.Fatalf(err.Error())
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
