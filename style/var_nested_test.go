package style

import "testing"

func TestNestedVarIndirection(t *testing.T) {
	m := Map{Declarations: map[string]Declaration{
		"--space-lg":    {Prop: "--space-lg", Val: "50px"},
		"--page-margin": {Prop: "--page-margin", Val: "var(--space-lg)"},
		"width":         {Prop: "width", Val: "calc(1200px - var(--page-margin) * 2)"},
	}}
	if got := m.ResolveVars("calc(1200px - var(--page-margin) * 2)"); got != "calc(1200px -  50px * 2)" && got != "calc(1200px - 50px * 2)" {
		t.Errorf("ResolveVars = %q", got)
	}
	if got := m.Css("--page-margin"); got != "50px" {
		t.Errorf("Css(--page-margin) = %q, want 50px", got)
	}
	if got := m.Css("width"); got != "1100px" {
		t.Errorf("Css(width) = %q, want 1100px", got)
	}
}
