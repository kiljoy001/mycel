package js

import (
	"strings"
	"testing"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func TestTmpStyleSet(t *testing.T) {
	h := `<html><body></body></html>`
	doc, _ := html.Parse(strings.NewReader(h))
	root := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	s, _, _, _ := Start(&advancedDomFetcher{}, root)
	_, err := s.Runtime.RunString(`
		const d = document.createElement('div');
		d.style.height = '200px';
		d.style.width = '100px';
		document.body.appendChild(d);
		if (d.getAttribute('style') !== 'height: 200px; width: 100px;' && d.getAttribute('style') !== 'width: 100px; height: 200px;') throw new Error('attr: ' + d.getAttribute('style'));
		const cs = getComputedStyle(d);
		if (cs.height !== '200px') throw new Error('computed height: ' + cs.height);
		if (d.style.height !== '200px') throw new Error('inline height: ' + d.style.height);
	`)
	if err != nil {
		t.Fatal(err)
	}
}
