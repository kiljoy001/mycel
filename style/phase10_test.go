package style

import (
	"testing"
)

func TestPhase10Getters(t *testing.T) {
	m := Map{
		Declarations: map[string]Declaration{
			"text-decoration": {Val: "underline"},
			"border-style":    {Val: "dashed"},
			"border-color":    {Val: "#ff0000"},
			"cursor":          {Val: "pointer"},
		},
	}

	if m.TextDecoration() != "underline" {
		t.Errorf("expected underline, got %v", m.TextDecoration())
	}
	if m.BorderStyle() != "dashed" {
		t.Errorf("expected dashed, got %v", m.BorderStyle())
	}
	if m.BorderColor() != "#ff0000" {
		t.Errorf("expected #ff0000, got %v", m.BorderColor())
	}
	if m.Cursor() != "pointer" {
		t.Errorf("expected pointer, got %v", m.Cursor())
	}
}
