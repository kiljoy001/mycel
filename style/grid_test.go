package style

import (
	"testing"
)

func TestIsGrid(t *testing.T) {
	tests := []struct {
		css       string
		wantGrid  bool
		wantFlex  bool
	}{
		{"display: grid", true, false},
		{"display: inline-grid", true, false},
		{"display: flex", false, true},
		{"display: block", false, false},
		{"display: none", false, false},
	}

	for _, tt := range tests {
		s, err := Parse(tt.css, true)
		if err != nil {
			t.Fatalf("Parse(%q) error: %v", tt.css, err)
		}
		if len(s.Rules) == 0 || len(s.Rules[0].Declarations) == 0 {
			t.Fatalf("Parse(%q) got no declarations", tt.css)
		}
		m := Map{Declarations: make(map[string]Declaration)}
		for _, d := range s.Rules[0].Declarations {
			m.Declarations[d.Prop] = d
		}

		if got := m.IsGrid(); got != tt.wantGrid {
			t.Errorf("Map.IsGrid() for %q = %v, want %v", tt.css, got, tt.wantGrid)
		}
		if got := m.IsFlex(); got != tt.wantFlex {
			t.Errorf("Map.IsFlex() for %q = %v, want %v", tt.css, got, tt.wantFlex)
		}
	}
}

func TestGridProperties(t *testing.T) {
	// Use inline style format
	css := `display: grid; grid-template-columns: 1fr 2fr 100px; grid-template-rows: auto 200px; grid-auto-flow: column; grid-gap: 10px 20px;`
	s, err := Parse(css, true)
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}

	m := Map{Declarations: make(map[string]Declaration)}
	for _, r := range s.Rules {
		for _, d := range r.Declarations {
			for _, ed := range ExpandShorthand(d) {
				m.Declarations[ed.Prop] = ed
			}
		}
	}

	if !m.IsGrid() {
		t.Error("IsGrid() = false, want true")
	}

	if got := m.GridTemplateColumns(); got != "1fr 2fr 100px" {
		t.Errorf("GridTemplateColumns() = %q, want %q", got, "1fr 2fr 100px")
	}

	if got := m.GridTemplateRows(); got != "auto 200px" {
		t.Errorf("GridTemplateRows() = %q, want %q", got, "auto 200px")
	}

	if got := m.GridAutoFlow(); got != "column" {
		t.Errorf("GridAutoFlow() = %q, want %q", got, "column")
	}

	// Check gap expansion (grid-gap -> row-gap, column-gap)
	if rowGap, ok := m.RowGap(); !ok || rowGap != 10 {
		t.Errorf("RowGap() = %v, %v, want 10, true", rowGap, ok)
	}
	if colGap, ok := m.ColumnGap(); !ok || colGap != 20 {
		t.Errorf("ColumnGap() = %v, %v, want 20, true", colGap, ok)
	}
}

func TestGridShorthand(t *testing.T) {
	// Use inline style format
	css := "grid: 100px 1fr / 50px 1fr 1fr"
	s, err := Parse(css, true)
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}

	m := Map{Declarations: make(map[string]Declaration)}
	for _, r := range s.Rules {
		for _, d := range r.Declarations {
			for _, ed := range ExpandShorthand(d) {
				m.Declarations[ed.Prop] = ed
			}
		}
	}

	if got := m.GridTemplateRows(); got != "100px 1fr" {
		t.Errorf("GridTemplateRows() = %q, want %q", got, "100px 1fr")
	}

	if got := m.GridTemplateColumns(); got != "50px 1fr 1fr" {
		t.Errorf("GridTemplateColumns() = %q, want %q", got, "50px 1fr 1fr")
	}
}

func TestPlaceItemsShorthand(t *testing.T) {
	// Use inline style format
	css := "place-items: center start"
	s, err := Parse(css, true)
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}

	m := Map{Declarations: make(map[string]Declaration)}
	for _, r := range s.Rules {
		for _, d := range r.Declarations {
			for _, ed := range ExpandShorthand(d) {
				m.Declarations[ed.Prop] = ed
			}
		}
	}

	if got := m.AlignItems(); got != "center" {
		t.Errorf("AlignItems() = %q, want %q", got, "center")
	}

	if got := m.JustifyItems(); got != "start" {
		t.Errorf("JustifyItems() = %q, want %q", got, "start")
	}
}