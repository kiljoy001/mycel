package nodes

import (
	"fmt"
	"github.com/psilva261/mycel"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
	"strings"
	"testing"
)

func TestPath(t *testing.T) {
	buf := strings.NewReader(`
	<html>
		<body>
			<p>
				<b>bold stuff</b>
				<i>italic stuff</i>
				<a>link</a>
			</p>
		</body>
	</html>`)
	doc, err := html.Parse(buf)
	if err != nil {
		t.Fatalf("%v", err)
	}
	nt := NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	pList, err := nt.Query("p")
	if err != nil || len(pList) == 0 {
		t.Fatalf("p not found: %v", err)
	}
	p := pList[0]
	aList, err := p.Query("a")
	if err != nil || len(aList) == 0 {
		t.Fatalf("a not found: %v", err)
	}
	a := aList[0]
	fmt.Printf("%v\n", a.Data())
	if path, _ := a.Path(); path != mycel.PathPrefix+"/0/1/0/2" {
		t.Fatalf("%v", path)
	}
}

func TestQuery(t *testing.T) {
	buf := strings.NewReader(`
	<html>
		<body>
			<p>
				<b>bold stuff</b>
				<i>italic stuff</i>
				<a>link</a>
			</p>
		</body>
	</html>`)
	doc, err := html.Parse(buf)
	if err != nil {
		t.Fatalf("%v", err)
	}
	nt := NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	res, _ := nt.Query("b")
	if len(res) != 1 || res[0].Data() != "b" {
		t.Errorf("%+v", res)
	}
	res, _ = nt.Query("HTML > :nth-child(2) > :nth-child(1) > :nth-child(2)")
	if len(res) != 1 || res[0].Data() != "i" {
		t.Errorf("%+v", res[0])
	}
}
