package js

import (
	"testing"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func TestPhase3Methods(t *testing.T) {
	nt := nodes.NewNodeTree(&html.Node{Type: html.DocumentNode}, style.Map{}, make(map[*html.Node]style.Map), nil)
	script := `
		const el = document.createElement('div');
		el.innerHTML = '<span id="s1"></span>';
		el.insertAdjacentHTML('beforeend', '<span id="s2"></span>');
		console.log("Children length:", el.children.length);
		for (let i = 0; i < el.children.length; i++) {
			console.log("Child " + i + " id: " + el.children[i].id);
		}
		if (el.children.length !== 2) throw new Error("insertAdjacentHTML failed: " + el.children.length);
		if (el.children[1].id !== 's2') throw new Error("insertAdjacentHTML order failed, child 1 is " + el.children[1].id);

		const s3 = document.createElement('span');
		s3.id = 's3';
		el.insertAdjacentElement('afterbegin', s3);
		if (el.children[0].id !== 's3') throw new Error("insertAdjacentElement failed");

		el.insertAdjacentText('afterbegin', 'Hello');
		if (el.firstChild.textContent !== 'Hello') throw new Error("insertAdjacentText failed: " + el.firstChild.textContent);

		const c1 = document.createElement('div');
		c1.className = 'foo bar';
		const c2 = document.createElement('div');
		c2.className = 'foo';
		el.appendChild(c1);
		el.appendChild(c2);
		const foos = el.getElementsByClassName('foo');
		if (foos.length !== 2) throw new Error("getElementsByClassName failed: " + foos.length);
		const bars = el.getElementsByClassName('bar');
		if (bars.length !== 1) throw new Error("getElementsByClassName with one class failed: " + bars.length);

		const range = document.createRange();
		range.setStart(el, 0);
		range.setEnd(el, 1);
		if (range.collapsed) throw new Error("Range should not be collapsed");
		range.collapse(true);
		if (!range.collapsed) throw new Error("Range should be collapsed");

		const sel = window.getSelection();
		sel.removeAllRanges();
		sel.addRange(range);
		if (sel.rangeCount !== 1) throw new Error("Selection rangeCount failed: " + sel.rangeCount);
	`
	_, _, _, err := Start(nil, nt, script)
	if err != nil {
		t.Fatalf("Test failed: %v", err)
	}
}
