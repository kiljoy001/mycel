package style_test

import (
	"math"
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

func TestContainerQueryAxisUnitsResolveAgainstContainerSize(t *testing.T) {
	root := parseNodeTree(t, `<html><body><div id="container" style="container-type: size; width: 800px; height: 500px;"><div id="target"></div></div></body></html>`)
	target := queryOne(t, root, "#target")
	cs := target.Style()

	cases := []struct {
		in   string
		want float64
	}{
		{"1cqh", 5},
		{"2cqi", 16},
		{"3cqb", 15},
		{"4cqmin", 20},
		{"4cqmax", 32},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			got, _, err := style.ParseLength(&cs, tc.in)
			if err != nil {
				t.Fatalf("ParseLength(%q) failed: %v", tc.in, err)
			}
			if math.Abs(got-tc.want) > 0.0001 {
				t.Fatalf("expected %q to resolve to %vpx, got %vpx", tc.in, tc.want, got)
			}
		})
	}
}

func TestContainerQueryUnitsFallbackToParentSizeWhenNoContainerType(t *testing.T) {
	root := parseNodeTree(t, `<html><body><div id="parent" style="width: 300px; height: 200px;"><div id="target"></div></div></body></html>`)
	target := queryOne(t, root, "#target")
	cs := target.Style()

	gotW, _, err := style.ParseLength(&cs, "10cqw")
	if err != nil {
		t.Fatalf("ParseLength(10cqw) failed: %v", err)
	}
	if gotW != 30 {
		t.Fatalf("expected 10cqw to resolve to 30px from parent fallback, got %v", gotW)
	}

	gotH, _, err := style.ParseLength(&cs, "5cqh")
	if err != nil {
		t.Fatalf("ParseLength(5cqh) failed: %v", err)
	}
	if gotH != 10 {
		t.Fatalf("expected 5cqh to resolve to 10px from parent fallback, got %v", gotH)
	}
}

func TestContainerQueryUnitsWithoutContextResolveToZero(t *testing.T) {
	cs := style.Map{}
	got, unit, err := style.ParseLength(&cs, "5cqw")
	if err != nil {
		t.Fatalf("ParseLength(5cqw) failed: %v", err)
	}
	if unit != "cqw" {
		t.Fatalf("expected unit cqw, got %q", unit)
	}
	if got != 0 {
		t.Fatalf("expected 5cqw with no context to resolve to 0, got %v", got)
	}
}

func TestCalcWithContainerQueryUnits(t *testing.T) {
	root := parseNodeTree(t, `<html><body><div id="container" style="container-type: inline-size; width: 900px;"><div id="target"></div></div></body></html>`)
	target := queryOne(t, root, "#target")
	cs := target.Style()

	got, _, err := style.ParseLength(&cs, "calc(2cqw + 10px)")
	if err != nil {
		t.Fatalf("ParseLength(calc(2cqw + 10px)) failed: %v", err)
	}
	if got != 28 {
		t.Fatalf("expected calc(2cqw + 10px) to resolve to 28px, got %v", got)
	}
}

func TestCanonicalizeColorResolvesContainerQueryUnitsInCalc(t *testing.T) {
	rootWide := parseNodeTree(t, `<html><body><div id="container" style="container-type: inline-size; width: 1000px;"><div id="target"></div></div></body></html>`)
	targetWide := queryOne(t, rootWide, "#target")
	csWide := targetWide.Style()
	gotWide := style.CanonicalizeColor(&csWide, "color(srgb calc(0.5 + (sign(2cqw - 10px) * 0.1)) 0 0 / 0.51)")
	if gotWide != "color(srgb 0.6 0 0 / 0.51)" {
		t.Fatalf("unexpected canonicalized color for wide container: %q", gotWide)
	}

	rootNarrow := parseNodeTree(t, `<html><body><div id="container" style="container-type: inline-size; width: 100px;"><div id="target"></div></div></body></html>`)
	targetNarrow := queryOne(t, rootNarrow, "#target")
	csNarrow := targetNarrow.Style()
	gotNarrow := style.CanonicalizeColor(&csNarrow, "color(srgb calc(0.5 + (sign(2cqw - 10px) * 0.1)) 0 0 / 0.52)")
	if gotNarrow != "color(srgb 0.4 0 0 / 0.52)" {
		t.Fatalf("unexpected canonicalized color for narrow container: %q", gotNarrow)
	}
}
