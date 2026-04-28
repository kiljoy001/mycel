package style

import (
	"testing"
)

func TestPositioningHelpers(t *testing.T) {
	cs := Map{
		Declarations: map[string]Declaration{
			"position": {Val: "relative"},
			"top":      {Val: "10px"},
			"left":     {Val: "20px"},
			"z-index":  {Val: "100"},
		},
	}

	if got := cs.Position(); got != "relative" {
		t.Errorf("Position: got %v, want relative", got)
	}
	if zi, ok := cs.ZIndex(); !ok || zi != 100 {
		t.Errorf("ZIndex: got %v, %v, want 100, true", zi, ok)
	}
	if top, ok := cs.Top(); !ok || top != 10 {
		t.Errorf("Top: got %v, %v, want 10, true", top, ok)
	}
	if left, ok := cs.Left(); !ok || left != 20 {
		t.Errorf("Left: got %v, %v, want 20, true", left, ok)
	}

	// Test auto
	cs2 := Map{
		Declarations: map[string]Declaration{
			"position": {Val: "static"},
			"top":      {Val: "auto"},
			"z-index":  {Val: "auto"},
		},
	}
	if got := cs2.Position(); got != "static" {
		t.Errorf("Position default: got %v, want static", got)
	}
	if _, ok := cs2.ZIndex(); ok {
		t.Errorf("ZIndex auto: should return ok=false")
	}
	if _, ok := cs2.Top(); ok {
		t.Errorf("Top auto: should return ok=false")
	}
}
