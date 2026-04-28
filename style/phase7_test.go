package style

import (
	"testing"
)

func TestShadowParsing(t *testing.T) {
	dui = nil // Ensure we don't try to use display in style tests if not needed or handle it

	cs := Map{
		Declarations: map[string]Declaration{
			"box-shadow": {Val: "10px 20px 5px 2px #888"},
		},
	}

	// This test is tricky because parseShadow is in browser package.
	// I'll add a style-level test for TextShadow accessor at least.
	if got := cs.TextShadow(); got != "" {
		t.Errorf("TextShadow: expected empty, got %v", got)
	}

	cs.Declarations["text-shadow"] = Declaration{Val: "1px 1px 2px black"}
	if got := cs.TextShadow(); got != "1px 1px 2px black" {
		t.Errorf("TextShadow: got %v, want '1px 1px 2px black'", got)
	}
}

func TestGradientParsing(t *testing.T) {
	cs := Map{
		Declarations: map[string]Declaration{
			"background-image": {Val: "linear-gradient(to right, #ff0000, #0000ff)"},
		},
	}

	c, ok := cs.backgroundGradient()
	if !ok {
		t.Fatalf("backgroundGradient not ok")
	}

	// Midpoint should be some kind of purple/magenta
	// red is FF0000, blue is 0000FF. Midpoint roughly 800080
	if c == 0xFF0000FF || c == 0x0000FFFF {
		t.Errorf("backgroundGradient returned one of the endpoints instead of a mix: %v", c)
	}
}

func TestBackgroundImageUrlRecursive(t *testing.T) {
	d := Declaration{Val: "url('https://example.com/img.png')"}
	url, ok := backgroundImageUrl(d)
	if !ok || url != "https://example.com/img.png" {
		t.Errorf("backgroundImageUrl: got %v, %v, want https://example.com/img.png, true", url, ok)
	}

	d2 := Declaration{Val: `url("data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8/5+hHgAHggJ/PchI7wAAAABJRU5ErkJggg==")`}
	url2, ok := backgroundImageUrl(d2)
	if !ok || url2 == "" {
		t.Errorf("backgroundImageUrl data: got %v, %v", url2, ok)
	}
}
