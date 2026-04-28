package js

import (
	"strings"
	"testing"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func TestDOMParsing(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<html><body></body></html>"))
	nt := nodes.NewNodeTree(doc, style.Map{}, nil, nil)
	s, _, _, err := Start(nil, nt)
	if err != nil {
		t.Fatalf("Start error: %v", err)
	}

	tests := []struct {
		name string
		js   string
		want string
	}{
		{
			"DOMParser HTML",
			`
			var parser = new DOMParser();
			var doc = parser.parseFromString("<div>hello</div>", "text/html");
			doc.querySelector("div").textContent;
			`,
			"hello",
		},
		{
			"DOMParser XML",
			`
			var parser = new DOMParser();
			var doc = parser.parseFromString("<root><child>xml</child></root>", "text/xml");
			doc.querySelector("child").textContent;
			`,
			"xml",
		},
		{
			"XMLSerializer",
			`
			var parser = new DOMParser();
			var doc = parser.parseFromString("<root><child>data</child></root>", "text/xml");
			var serializer = new XMLSerializer();
			serializer.serializeToString(doc.querySelector("child"));
			`,
			"<child>data</child>",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			val, err := s.Runtime.RunString(tc.js)
			if err != nil {
				t.Fatalf("JS error: %v", err)
			}
			got := val.String()
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
