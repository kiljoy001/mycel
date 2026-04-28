package browser

import (
	"testing"

	"github.com/mjl-/duit"
	"github.com/psilva261/mycel/browser/duitx"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func TestTableAlignment(t *testing.T) {
	// Mock node tree for a table with aligned cells
	// <table>
	//   <tr>
	//     <td style="text-align: right">right</td>
	//     <td style="vertical-align: bottom">bottom</td>
	//   </tr>
	// </table>

	tableNode := &nodes.Node{
		DomSubtree: &html.Node{
			Type: html.ElementNode,
			Data: "table",
		},
	}
	tableNode.DomTree = tableNode
	trNode := &nodes.Node{
		DomSubtree: &html.Node{
			Type: html.ElementNode,
			Data: "tr",
		},
	}
	trNode.DomTree = trNode
	trNode.SetParent(tableNode)
	td1 := &nodes.Node{
		DomSubtree: &html.Node{
			Type: html.ElementNode,
			Data: "td",
		},
	}
	td1.DomTree = td1
	td1.SetParent(trNode)
	td1.Declarations = map[string]style.Declaration{
		"text-align": {Prop: "text-align", Val: "right"},
	}
	td2 := &nodes.Node{
		DomSubtree: &html.Node{
			Type: html.ElementNode,
			Data: "td",
		},
	}
	td2.DomTree = td2
	td2.SetParent(trNode)
	td2.Declarations = map[string]style.Declaration{
		"vertical-align": {Prop: "vertical-align", Val: "bottom"},
	}

	trNode.Children = []*nodes.Node{td1, td2}
	tableNode.Children = []*nodes.Node{trNode}

	table := NewTable(tableNode)
	if len(table.rows) != 1 {
		t.Fatalf("expected 1 row, got %v", len(table.rows))
	}

	b := &Browser{}
	b.dui = &duit.DUI{}
	el := table.Element(0, b, tableNode)
	if el == nil {
		t.Fatalf("Element returned nil")
	}

	ui := el.UI
	if box, ok := ui.(*duitx.Box); ok && len(box.Kids) == 1 {
		ui = box.Kids[0].UI
	}

	grid, ok := ui.(*duitx.Grid)
	if !ok {
		t.Fatalf("expected Grid, got %T", ui)
	}

	if len(grid.Haligns) != 2 || len(grid.Valigns) != 2 {
		t.Fatalf("expected 2 haligns/valigns, got %v/%v", len(grid.Haligns), len(grid.Valigns))
	}

	if grid.Haligns[0] != duit.HalignRight {
		t.Errorf("expected HalignRight for td1, got %v", grid.Haligns[0])
	}
	if grid.Valigns[1] != duit.ValignBottom {
		t.Errorf("expected ValignBottom for td2, got %v", grid.Valigns[1])
	}
}
