package js

import (
	"strings"
	"testing"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func TestDOMComplianceFinal(t *testing.T) {
	buf := strings.NewReader(`
	<html>
		<body>
			<div id="d1" style="color: blue;">
				<p id="p1">text</p>
			</div>
		</body>
	</html>`)
	doc, _ := html.Parse(buf)
	nt := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	js, _, _, err := Start(nil, nt)
	if err != nil {
		t.Fatalf("Start error: %v", err)
	}

	scripts := []string{
		`
		const d1 = document.getElementById("d1");
		const p1 = document.getElementById("p1");
		
		// 1. Check contains/compareDocumentPosition
		if (!d1.contains(p1)) throw new Error("d1 should contain p1");
		if (p1.contains(d1)) throw new Error("p1 should not contain d1");
		const pos = d1.compareDocumentPosition(p1);
		if (!(pos & 16)) throw new Error("d1 should contain p1 (bit 16)");

		// 2. Check style proxy (camelCase to kebab-case)
		d1.style.backgroundColor = "red";
		if (d1.style.backgroundColor !== "red") throw new Error("style.backgroundColor not set correctly, got " + d1.style.backgroundColor);
		
		// 3. Check performance/XMLHttpRequest
		if (typeof performance.now() !== "number") throw new Error("performance.now() failed");
		const xhr = new XMLHttpRequest();
		if (typeof xhr.open !== "function") throw new Error("XMLHttpRequest.open is not a function");
		`,
	}

	for _, s := range scripts {
		_, err := js.Runtime.RunString(s)
		if err != nil {
			t.Errorf("Script error: %v", err)
		}
	}
}
