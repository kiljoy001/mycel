package browser

import (
	"strconv"
	"strings"

	"github.com/mjl-/duit"
	"github.com/psilva261/mycel/browser/duitx"
	log "github.com/psilva261/mycel/logger"
	"github.com/psilva261/mycel/nodes"
	"golang.org/x/net/html"
)

type Table struct {
	rows []*TableRow
}

func NewTable(n *nodes.Node) (t *Table) {
	t = &Table{
		rows: make([]*TableRow, 0, 10),
	}

	if n.Text != "" || n.Data() != "table" {
		log.Printf("invalid table root")
		return nil
	}

	// Order: thead, multiple tbody, tfoot
	// Also handle direct tr children
	sections := []string{"thead", "tbody", "tfoot"}
	foundSection := false
	for _, s := range sections {
		for _, c := range n.RenderedChildren() {
			if c.Data() == s {
				foundSection = true
				for _, rowNode := range c.RenderedChildren() {
					if rowNode.Data() == "tr" {
						t.rows = append(t.rows, NewTableRow(rowNode))
					}
				}
			}
		}
	}

	if !foundSection {
		for _, c := range n.RenderedChildren() {
			if c.Data() == "tr" {
				t.rows = append(t.rows, NewTableRow(c))
			}
		}
	}
	return
}

func (t *Table) numColsMin() (min int) {
	min = t.numColsMax()
	for _, r := range t.rows {
		if l := len(r.columns); l < min {
			min = l
		}
	}
	return
}

func (t *Table) numColsMax() (max int) {
	for _, r := range t.rows {
		cols := 0
		for _, td := range r.columns {
			cs := 1
			if val := td.Attr("colspan"); val != "" {
				if n, err := strconv.Atoi(val); err == nil && n > 0 {
					cs = n
				}
			}
			cols += cs
		}
		if cols > max {
			max = cols
		}
	}
	return
}

func (t *Table) Element(r int, b *Browser, n *nodes.Node) *Element {
	numRows := len(t.rows)
	numCols := t.numColsMax()

	// For now, always try to use Grid if we have rows
	if numRows == 0 || numCols == 0 {
		return nil
	}

	uis := make([]duit.UI, 0, numRows*numCols)
	colSpans := make([]int, 0, numRows*numCols)
	rowSpans := make([]int, 0, numRows*numCols)
	haligns := make([]duit.Halign, 0, numRows*numCols)
	valigns := make([]duit.Valign, 0, numRows*numCols)

	for _, row := range t.rows {
		colsUsed := 0
		addEmpty := func() {
			uis = append(uis, &duit.Box{})
			haligns = append(haligns, duit.HalignLeft)
			valigns = append(valigns, duit.ValignTop)
			colSpans = append(colSpans, 1)
			rowSpans = append(rowSpans, 1)
		}
		for _, td := range row.columns {
			var cellUI duit.UI = NodeToBox(r+1, b, td)
			if cellUI == nil {
				cellUI = &duit.Box{}
			}
			uis = append(uis, cellUI)
			haligns = append(haligns, td.Style().TextAlign())
			valigns = append(valigns, td.Style().VerticalAlign())
			colSpans = append(colSpans, 1)
			rowSpans = append(rowSpans, 1)

			cs := 1
			if val := td.Attr("colspan"); val != "" {
				if n, err := strconv.Atoi(val); err == nil && n > 0 {
					cs = n
				}
			}
			// The grid renderer positions one kid per column. Expand colspan by
			// adding empty cells so each row has exactly numCols kids.
			for k := 1; k < cs; k++ {
				addEmpty()
			}
			colsUsed += cs
		}
		for ; colsUsed < numCols; colsUsed++ {
			addEmpty()
		}
	}
	padding := make([]duit.Space, numCols)
	for i := 0; i < numCols; i++ {
		p := duit.SpaceXY(0, 3)
		if b != nil && b.dui != nil && b.dui.Display != nil {
			padding[i] = b.dui.ScaleSpace(p)
		} else {
			padding[i] = p
		}
	}

	return NewElement(
		b,
		&duitx.Grid{
			Columns: numCols,
			Rows:    numRows,
			RowSpan: rowSpans,
			ColSpan: colSpans,
			Padding: padding,
			Haligns: haligns,
			Valigns: valigns,
			Kids:    duit.NewKids(uis...),
		},
		n,
	)
}

type TableRow struct {
	n       *nodes.Node
	columns []*nodes.Node
}

func NewTableRow(n *nodes.Node) (tr *TableRow) {
	tr = &TableRow{
		n:       n,
		columns: make([]*nodes.Node, 0, 5),
	}

	if n.Type() != html.ElementNode || n.Data() != "tr" {
		log.Printf("invalid tr root")
		return nil
	}

	for _, c := range n.RenderedChildren() {
		if c.Type() == html.TextNode && strings.TrimSpace(c.Data()) == "" {
			continue
		}
		if c.DomSubtree.Data == "td" || c.DomSubtree.Data == "th" {
			tr.columns = append(tr.columns, c)
		} else {
			log.Printf("unexpected row element '%v' (%v)", c.Data(), c.Type())
		}
	}

	return tr
}
