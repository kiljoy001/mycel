package js

import (
	"strings"
	"testing"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func TestInlineScriptExecutionAndVisibility(t *testing.T) {
	htmlStr := `
	<html>
	<head>
	<style>
		script, style { display: none; }
	</style>
	</head>
	<body>
	<h1 id="title">Hello</h1>
	<script>
		document.getElementById("title").textContent = "JS Worked";
		document.write('<div id="dyn">Dynamic</div>');
	</script>
	</body>
	</html>
	`
	r := strings.NewReader(htmlStr)
	doc, err := html.ParseWithOptions(r, html.ParseOptionEnableScripting(true))
	if err != nil {
		t.Fatalf(err.Error())
	}

	stylesheets := style.AddOnCSS
	nodeMap, err := style.FetchNodeMap(doc, stylesheets)
	if err != nil {
		t.Fatalf(err.Error())
	}
	nt := nodes.NewNodeTree(doc, style.Map{}, nodeMap, nil)

	scripts := Scripts(nt, make(map[string]string))
	if len(scripts) != 1 {
		t.Errorf("expected 1 script, got %v", len(scripts))
	}

	_, _, changed, err := Start(nil, nt, scripts...)
	if err != nil {
		t.Fatalf("Start error: %v", err)
	}
	if !changed {
		t.Errorf("expected changed=true")
	}

	// 1. Verify JS execution modified the DOM (getElementById)
	h1 := nt.Find("h1")
	if h1 == nil {
		t.Fatalf("h1 not found")
	}
	if txt := h1.TextContent(); txt != "JS Worked" {
		t.Errorf("expected 'JS Worked', got %q", txt)
	}

	// 2. Verify document.write worked
	div := nt.Find("div")
	if div == nil {
		t.Errorf("document.write failed to insert div")
	} else if id := div.Attr("id"); id != "dyn" {
		t.Errorf("expected div id 'dyn', got %q", id)
	}

	// 3. Verify scripts are hidden from rendering visibility (styling fix)
	content := nt.ContentString(true)
	if strings.Contains(content, "document.getElementById") {
		t.Errorf("Script source code leaked into ContentString")
	}
}
