package js

import "testing"

func TestWPTRangeComparePoint(t *testing.T) {
	runWPT(t, "dom/ranges/Range-comparePoint.html", "")
}

func TestWPTRangeIsPointInRange(t *testing.T) {
	runWPT(t, "dom/ranges/Range-isPointInRange.html", "")
}

func TestWPTRangeIntersectsNode(t *testing.T) {
	runWPT(t, "dom/ranges/Range-intersectsNode.html", "")
}

func TestWPTRangeSet(t *testing.T) {
	runWPT(t, "dom/ranges/Range-set.html", "")
}

func TestWPTRangeCompareBoundaryPoints(t *testing.T) {
	runWPT(t, "dom/ranges/Range-compareBoundaryPoints.html", "")
}

func TestWPTRangeConstructor(t *testing.T) {
	runWPT(t, "dom/ranges/Range-constructor.html", "")
}

