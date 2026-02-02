package js

import (
	"fmt"
	"strings"
	"testing"
	"testing/quick"

	"github.com/psilva261/mycel"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

type mockFetcher struct {
	ctx mycel.Fetcher
}

func (m *mockFetcher) Get(url string) ([]byte, error) { return nil, nil }

// TestJSExecutionProperty verifies that basic JS execution works and modifies the state as expected.
func TestJSExecutionProperty(t *testing.T) {
	f := func(val string) bool {
		// Avoid strings that might break JS syntax
		safeVal := strings.ReplaceAll(val, "'", "\\'")
		safeVal = strings.ReplaceAll(safeVal, "\n", " ")
		script := fmt.Sprintf("var x = '%s'; x;", safeVal)

		j, _, _, err := Start(nil, nil, script)
		if err != nil {
			return false
		}
		defer j.Stop()

		res, err := j.Runtime.RunString("x")
		if err != nil {
			return false
		}
		return res.String() == val
	}

	if err := quick.Check(f, &quick.Config{MaxCount: 100}); err != nil {
		t.Error(err)
	}
}

// TestJSDomVisibilityProperty verifies that JS can "see" and modify elements.
func TestJSDomVisibilityProperty(t *testing.T) {
	f := func(id string) bool {
		if id == "" || strings.ContainsAny(id, " '\"<>\n") {
			return true
		}

		htm := fmt.Sprintf(`<html><body><div id="%s"></div></body></html>`, id)
		r := strings.NewReader(htm)
		doc, err := html.Parse(r)
		if err != nil {
			return false
		}
		nt := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)

		script := fmt.Sprintf("document.getElementById('%s').id = '%s_mod';", id, id)

		_, resHtm, _, err := Start(nil, nt, script)
		if err != nil {
			return false
		}

		return strings.Contains(resHtm, id+"_mod")
	}

	if err := quick.Check(f, &quick.Config{MaxCount: 50}); err != nil {
		t.Error(err)
	}
}
