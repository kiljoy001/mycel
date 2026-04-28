package browser

import (
	"encoding/json"
	"fmt"
	"io/ioutil"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kjk/flex"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

type TestCase struct {
	Name     string                 `json:"name"`
	Html     string                 `json:"html"`
	Css      string                 `json:"css"`
	HoverId  string                 `json:"hoverId"`
	Expected map[string]ExpectedDim `json:"expected"`
}

type ExpectedDim struct {
	Width  int  `json:"width"`
	Height int  `json:"height"`
	X      *int `json:"x,omitempty"`
	Y      *int `json:"y,omitempty"`
}

func TestLayoutCompliance(t *testing.T) {
	files, err := filepath.Glob("testdata/layout/*.json")
	if err != nil {
		t.Fatal(err)
	}

	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			data, err := ioutil.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var tests []TestCase
			if err := json.Unmarshal(data, &tests); err != nil {
				t.Fatal(err)
			}

			for _, tc := range tests {
				t.Run(tc.Name, func(t *testing.T) {
					runComplianceTest(t, tc)
				})
			}
		})
	}
}

func runComplianceTest(t *testing.T, tc TestCase) {
	cleanup := EnableHeadlessMode()
	defer cleanup()

	// Parse HTML to Node Tree
	nt, _, err := digestTestHtm(tc.Html, tc.Css)
	if err != nil {
		t.Fatalf("digestTestHtm: %v", err)
	}

	if tc.HoverId != "" {
		nt.Traverse(func(r int, n *nodes.Node) {
			if n.Attr("id") == tc.HoverId {
				n.Hovered = true
			}
		})
	}

	// Run Flex Layout
	flexRoot := Flexify(nt)

	// Check Dimensions
	for id, expected := range tc.Expected {
		fn := findFlexNodeById(flexRoot, id)
		if fn == nil {
			t.Errorf("Element #%s not found", id)
			continue
		}

		w := int(fn.LayoutGetWidth())
		h := int(fn.LayoutGetHeight())
		x := int(fn.LayoutGetLeft())
		y := int(fn.LayoutGetTop())

		if w != expected.Width {
			t.Errorf("#%s Width: got %d, want %d", id, w, expected.Width)
		}

		if expected.Height > 0 && h != expected.Height {
			t.Errorf("#%s Height: got %d, want %d", id, h, expected.Height)
		}

		if expected.X != nil && x != *expected.X {
			t.Errorf("#%s X: got %d, want %d", id, x, *expected.X)
		}

		if expected.Y != nil && y != *expected.Y {
			t.Errorf("#%s Y: got %d, want %d", id, y, *expected.Y)
		}
	}
}

func findFlexNodeById(fn *flex.Node, id string) *flex.Node {
	if n, ok := fn.Context.(*nodes.Node); ok {
		if n.Attr("id") == id {
			return fn
		}
	}
	for _, child := range fn.Children {
		if res := findFlexNodeById(child, id); res != nil {
			return res
		}
	}
	return nil
}

// digestTestHtm is a copy of digestHtm from browser_test.go, adapted for this test file
func digestTestHtm(htm string, extraCss string) (nt *nodes.Node, boxed *Element, err error) {
	doc, err := html.ParseWithOptions(
		strings.NewReader(string(htm)),
		html.ParseOptionEnableScripting(false),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("parse html: %w", err)
	}
	body := grepTest(doc, "body")
	b := &Browser{}
	b.client = &http.Client{}
	u, err := url.Parse("https://example.com")
	if err != nil {
		return nil, nil, fmt.Errorf("parse url: %w", err)
	}
	b.History.Push(u, 0)
	nm, err := style.FetchNodeMap(doc, style.AddOnCSS+"\n"+extraCss)
	if err != nil {
		return nil, nil, fmt.Errorf("FetchNodeMap: %w", err)
	}

	nt = nodes.NewNodeTree(body, style.Map{}, nm, nil)
	boxed = NodeToBox(0, b, nt)

	return
}

func grepTest(n *html.Node, tag string) *html.Node {
	var t *html.Node
	if n.Type == html.ElementNode {
		if n.Data == tag {
			return n
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		res := grepTest(c, tag)
		if res != nil {
			t = res
		}
	}
	return t
}
