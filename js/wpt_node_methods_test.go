package js

import "testing"

func TestWPTNodeContains(t *testing.T) {
	runWPT(t, "dom/nodes/Node-contains.html", "")
}

func TestWPTNodeCompareDocumentPosition(t *testing.T) {
	runWPT(t, "dom/nodes/Node-compareDocumentPosition.html", "")
}
