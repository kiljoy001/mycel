package style

import (
	"testing"
)

func TestParseQuery(t *testing.T) {
	mqs, err := parseQuery(`only screen and (max-width: 600px)`)
	if err != nil {
		t.Fail()
	}
	if len(mqs) != 1 {
		t.Fail()
	}
	mq := mqs[0]
	if mq.inverse || mq.typ != "screen" || len(mq.exprs) != 1 {
		t.Fail()
	}
	expr := mq.exprs[0]
	if expr.modifier != "max" || expr.feature != "width" || expr.value != "600px" {
		t.Fail()
	}
}

func TestMatchQuery(t *testing.T) {
	matching := map[string]string{
		"type":  "screen",
		"width": "500",
	}
	notMatching := map[string]string{
		"type":  "screen",
		"width": "700",
	}
	yes, err := MatchQuery(`only screen and (max-width: 600px)`, matching)
	if err != nil {
		t.Fail()
	}
	t.Logf("%v", yes)
	if !yes {
		t.Fail()
	}
	yes, err = MatchQuery(`only screen and (max-width: 600px)`, notMatching)
	if err != nil {
		t.Fatalf("%v", err)
	}
	t.Logf("%v", yes)
	if yes {
		t.Fail()
	}
}

func TestParseQueryMultipleExpressions(t *testing.T) {
	mqs, err := parseQuery(`screen and (max-width: 600px) and (orientation: portrait)`)
	if err != nil {
		t.Fatalf("parseQuery failed: %v", err)
	}
	if len(mqs) != 1 {
		t.Fatalf("expected 1 media query, got %d", len(mqs))
	}
	if got := len(mqs[0].exprs); got != 2 {
		t.Fatalf("expected 2 expressions, got %d", got)
	}
}

func TestMatchQueryRequiresAllExpressionsToMatch(t *testing.T) {
	vals := map[string]string{
		"type":        "screen",
		"width":       "500px",
		"orientation": "landscape",
	}
	yes, err := MatchQuery(`screen and (max-width: 600px) and (orientation: portrait)`, vals)
	if err != nil {
		t.Fatalf("MatchQuery failed: %v", err)
	}
	if yes {
		t.Fatalf("expected non-match when orientation fails, got match")
	}
}

func TestMatchQueryAspectRatioFractions(t *testing.T) {
	vals := map[string]string{
		"type":         "screen",
		"aspect-ratio": "16/9",
	}
	yes, err := MatchQuery(`screen and (aspect-ratio: 16/9)`, vals)
	if err != nil {
		t.Fatalf("MatchQuery failed: %v", err)
	}
	if !yes {
		t.Fatalf("expected aspect-ratio fraction to match")
	}
}
