package style

import (
	"testing"
)

func TestResolveVars(t *testing.T) {
	cs := Map{
		Declarations: make(map[string]Declaration),
	}
	cs.Declarations["--a"] = Declaration{Val: "10px"}
	cs.Declarations["--b"] = Declaration{Val: "var(--a)"}
	cs.Declarations["--c"] = Declaration{Val: "var(--b)"}
	cs.Declarations["--d"] = Declaration{Val: "var(--c, 20px)"}
	cs.Declarations["--e"] = Declaration{Val: "var(--missing, var(--a))"}
	cs.Declarations["--circ-a"] = Declaration{Val: "var(--circ-b)"}
	cs.Declarations["--circ-b"] = Declaration{Val: "var(--circ-a)"}

	tests := []struct {
		input    string
		expected string
	}{
		{"var(--a)", "10px"},
		{"var(--b)", "10px"},
		{"var(--c)", "10px"},
		{"var(--d)", "10px"},
		{"var(--e)", "10px"},
		{"var(--missing, 30px)", "30px"},
		{"var(--circ-a)", ""},
		{"padding: var(--b) var(--a)", "padding: 10px 10px"},
	}

	for _, tt := range tests {
		got := cs.ResolveVars(tt.input)
		if got != tt.expected {
			t.Errorf("ResolveVars(%q) = %q, want %q", tt.input, got, tt.expected)
		}
	}
}

func TestCalcAdvanced(t *testing.T) {
	cs := Map{
		Declarations: make(map[string]Declaration),
	}
	cs.Declarations["--base"] = Declaration{Val: "10px"}

	tests := []struct {
		input    string
		expected float64
	}{
		{"calc(min(10px, 20px))", 10},
		{"calc(max(10px, 20px))", 20},
		{"calc(clamp(15px, 10px, 20px))", 15},
		{"calc(clamp(5px, 10px, 20px))", 10},
		{"calc(clamp(25px, 10px, 20px))", 20},
		{"calc(abs(-10px))", 10},
		{"calc(sign(-10px))", -1},
		{"calc(var(--base) * 2)", 20},
		{"calc(min(var(--base), 5px))", 5},
	}

	for _, tt := range tests {
		val, _, err := calc(&cs, tt.input)
		if err != nil {
			t.Errorf("calc(%q) error: %v", tt.input, err)
			continue
		}
		if val != tt.expected {
			t.Errorf("calc(%q) = %f, want %f", tt.input, val, tt.expected)
		}
	}
}

func TestColorWithVarsAndCalc(t *testing.T) {
	cs := Map{
		Declarations: make(map[string]Declaration),
	}
	cs.Declarations["--r"] = Declaration{Val: "255"}
	cs.Declarations["--g"] = Declaration{Val: "calc(50 + 50)"}
	cs.Declarations["--blue"] = Declaration{Val: "blue"}

	tests := []struct {
		input    string
		expected string
	}{
		{"var(--blue)", "rgb(0 0 255)"},
		{"rgb(var(--r), 0, 0)", "rgb(255 0 0)"},
		{"rgb(0, var(--g), 0)", "rgb(0 100 0)"},
		{"rgb(0, 0, calc(100 + 100))", "rgb(0 0 200)"},
	}

	for _, tt := range tests {
		got := CanonicalizeColor(&cs, tt.input)
		if got != tt.expected {
			t.Errorf("CanonicalizeColor(%q) = %q, want %q", tt.input, got, tt.expected)
		}
	}
}

func TestBorderRadius(t *testing.T) {
	d := Declaration{Prop: "border-radius", Val: "10px 20px 30px 40px"}
	expanded := expandBorderRadiusShorthand(d)

	expected := map[string]string{
		"border-top-left-radius":     "10px",
		"border-top-right-radius":    "20px",
		"border-bottom-right-radius": "30px",
		"border-bottom-left-radius":  "40px",
	}

	if len(expanded) != 4 {
		t.Fatalf("expected 4 declarations, got %d", len(expanded))
	}

	for _, ed := range expanded {
		if val, ok := expected[ed.Prop]; !ok || val != ed.Val {
			t.Errorf("unexpected expansion for %s: got %s, want %s", ed.Prop, ed.Val, val)
		}
	}

	cs := Map{
		Declarations: make(map[string]Declaration),
	}
	for _, ed := range expanded {
		cs.Declarations[ed.Prop] = ed
	}

	tl, tr, br, bl := cs.BorderRadius()
	if tl != 10 || tr != 20 || br != 30 || bl != 40 {
		t.Errorf("BorderRadius() = %v, %v, %v, %v, want 10, 20, 30, 40", tl, tr, br, bl)
	}
}

func TestCalcPercentage(t *testing.T) {
	cs := Map{
		Declarations: make(map[string]Declaration),
	}
	f, unit, err := calc(&cs, "calc(90%)")
	if err != nil {
		t.Fatalf("calc(90%%) error: %v", err)
	}
	if f != 90 || unit != "%" {
		t.Errorf("calc(90%%) = %v, %q, want 90, \"%%\"", f, unit)
	}
}
