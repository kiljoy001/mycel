package browser

import (
	"strconv"
	"strings"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

// GridContainer represents a CSS Grid container
type GridContainer struct {
	Node         *nodes.Node
	ExplicitCols []style.TrackSize
	ExplicitRows []style.TrackSize
	AutoCols     []style.TrackSize
	AutoRows     []style.TrackSize
	GapRow       float64
	GapCol       float64
	AutoFlow     string // "row", "column", "dense", "row dense", "column dense"
	JustifyItems string
	AlignItems   string
	Items        []*GridItem
}

// GridItem represents a CSS Grid item
type GridItem struct {
	Node     *nodes.Node
	ColStart int // 1-indexed, 0 means auto
	ColEnd   int // 1-indexed, 0 means auto, negative means span
	RowStart int
	RowEnd   int
	Area     string
}

// GridLayout holds computed grid layout
type GridLayout struct {
	Container *GridContainer
	ColSizes  []float64 // Computed column sizes in pixels
	RowSizes  []float64 // Computed row sizes in pixels
	Items     []*GridItemLayout
}

// GridItemLayout holds computed position for a grid item
type GridItemLayout struct {
	Item     *GridItem
	X, Y     float64 // Position
	Width    float64
	Height   float64
	ColStart int
	ColEnd   int
	RowStart int
	RowEnd   int
}

// parseGridLine parses a single grid line value
// Returns: 0 for auto, positive for explicit line number, negative for span value
func parseGridLine(s string) int {
	s = strings.TrimSpace(s)
	s = strings.ToLower(s)

	if s == "" || s == "auto" {
		return 0
	}

	// Check for "span N" syntax
	if strings.HasPrefix(s, "span ") {
		spanStr := strings.TrimPrefix(s, "span ")
		spanStr = strings.TrimSpace(spanStr)
		if n, err := strconv.Atoi(spanStr); err == nil {
			return -n // negative indicates span
		}
		return -1 // span without number defaults to 1
	}

	// Parse as line number
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}

	return 0
}

// parseGridLineShorthand parses grid-column or grid-row shorthand
// e.g., "1", "1 / 3", "span 2", "2 / span 3"
func parseGridLineShorthand(s string) (start, end int) {
	s = strings.TrimSpace(s)
	s = strings.ToLower(s)

	if s == "" || s == "auto" {
		return 0, 0
	}

	// Check for slash separator
	if strings.Contains(s, "/") {
		parts := strings.SplitN(s, "/", 2)
		start = parseGridLine(strings.TrimSpace(parts[0]))
		end = parseGridLine(strings.TrimSpace(parts[1]))
		return
	}

	// Single value - could be start line OR span
	// "span N" means auto start, span N
	if strings.HasPrefix(s, "span ") {
		start = 0              // auto
		end = parseGridLine(s) // will return negative for span
		return
	}

	// Otherwise it's a start line only, end is auto
	start = parseGridLine(s)
	end = 0
	return
}

// parseGridPlacement parses grid-column or grid-row property from a style.Map
func parseGridPlacement(cs *style.Map, startProp, endProp, shorthandProp string) (start, end int) {
	// First check for shorthand
	if shorthand := cs.Css(shorthandProp); shorthand != "" && shorthand != "auto" {
		return parseGridLineShorthand(shorthand)
	}

	// Otherwise check individual properties
	start = parseGridLine(cs.Css(startProp))
	end = parseGridLine(cs.Css(endProp))
	return
}

// Gridify creates a GridContainer from a nodes.Node tree
func Gridify(root *nodes.Node) *GridContainer {
	if root == nil || !root.Style().IsGrid() {
		return nil
	}

	cs := root.Style()
	container := &GridContainer{
		Node: root,
	}

	// Parse track templates
	var err error
	container.ExplicitCols, err = style.ParseTrackList(cs.GridTemplateColumns(), &cs)
	if err != nil {
		container.ExplicitCols = nil
	}

	container.ExplicitRows, err = style.ParseTrackList(cs.GridTemplateRows(), &cs)
	if err != nil {
		container.ExplicitRows = nil
	}

	// Parse auto tracks
	container.AutoCols, err = style.ParseTrackList(cs.GridAutoColumns(), &cs)
	if err != nil {
		container.AutoCols = []style.TrackSize{{Type: style.TrackAuto}}
	}

	container.AutoRows, err = style.ParseTrackList(cs.GridAutoRows(), &cs)
	if err != nil {
		container.AutoRows = []style.TrackSize{{Type: style.TrackAuto}}
	}

	// Parse gap
	if rowGap, ok := cs.RowGap(); ok {
		container.GapRow = rowGap
	}
	if colGap, ok := cs.ColumnGap(); ok {
		container.GapCol = colGap
	}

	// Parse auto-flow
	container.AutoFlow = cs.GridAutoFlow()

	// Parse alignment
	container.JustifyItems = cs.JustifyItems()
	container.AlignItems = cs.AlignItems()

	// Collect grid items
	for _, child := range root.RenderedChildren() {
		if child.IsDisplayNone() {
			continue
		}
		// Check if this is an element node
		if child.DomSubtree != nil && child.DomSubtree.Type == html.ElementNode {
			item := createGridItem(child)
			container.Items = append(container.Items, item)
		}
	}

	return container
}

// createGridItem creates a GridItem from a child node
func createGridItem(node *nodes.Node) *GridItem {
	cs := node.Style()
	item := &GridItem{
		Node: node,
	}

	// Parse grid-column
	item.ColStart, item.ColEnd = parseGridPlacement(&cs,
		"grid-column-start", "grid-column-end", "grid-column")

	// Parse grid-row
	item.RowStart, item.RowEnd = parseGridPlacement(&cs,
		"grid-row-start", "grid-row-end", "grid-row")

	// Parse grid-area (named area, not implemented yet)
	item.Area = cs.GridArea()

	return item
}

// CalculateGridLayout computes the final grid layout
func CalculateGridLayout(grid *GridContainer, width, height float64) *GridLayout {
	if grid == nil {
		return nil
	}

	layout := &GridLayout{
		Container: grid,
		Items:     make([]*GridItemLayout, 0, len(grid.Items)),
	}

	// Determine number of columns and rows
	numCols := len(grid.ExplicitCols)
	numRows := len(grid.ExplicitRows)

	// If no explicit tracks, create implicit tracks
	if numCols == 0 {
		numCols = 1
		layout.ColSizes = []float64{width}
	} else {
		layout.ColSizes = make([]float64, numCols)
	}

	if numRows == 0 {
		numRows = 1
		layout.RowSizes = []float64{height}
	} else {
		layout.RowSizes = make([]float64, numRows)
	}

	// Resolve track sizes
	layout.ColSizes = resolveTracks(grid.ExplicitCols, width, grid.GapCol)
	layout.RowSizes = resolveTracks(grid.ExplicitRows, height, grid.GapRow)

	// Determine auto-flow direction
	flowRow := true // default is "row"
	if grid.AutoFlow == "column" || grid.AutoFlow == "column dense" {
		flowRow = false
	}
	dense := grid.AutoFlow == "dense" || grid.AutoFlow == "row dense" || grid.AutoFlow == "column dense"

	// Track occupied cells for auto-placement
	occupied := make(map[[2]int]bool)

	// Helper to check if cells are available
	canPlace := func(colStart, colEnd, rowStart, rowEnd int) bool {
		for c := colStart; c < colEnd; c++ {
			for r := rowStart; r < rowEnd; r++ {
				if occupied[[2]int{c, r}] {
					return false
				}
			}
		}
		return true
	}

	// Helper to mark cells as occupied
	markOccupied := func(colStart, colEnd, rowStart, rowEnd int) {
		for c := colStart; c < colEnd; c++ {
			for r := rowStart; r < rowEnd; r++ {
				occupied[[2]int{c, r}] = true
			}
		}
	}

	// First pass: place explicitly positioned items
	var autoItems []*GridItem
	for _, item := range grid.Items {
		if item.ColStart > 0 || item.RowStart > 0 {
			// Item has explicit position
			itemLayout := &GridItemLayout{Item: item}

			// Determine column placement
			if item.ColStart > 0 {
				itemLayout.ColStart = item.ColStart
			} else {
				itemLayout.ColStart = 1
			}

			if item.ColEnd < 0 {
				itemLayout.ColEnd = itemLayout.ColStart - item.ColEnd
			} else if item.ColEnd > 0 {
				itemLayout.ColEnd = item.ColEnd
			} else {
				itemLayout.ColEnd = itemLayout.ColStart + 1
			}

			// Determine row placement
			if item.RowStart > 0 {
				itemLayout.RowStart = item.RowStart
			} else {
				itemLayout.RowStart = 1
			}

			if item.RowEnd < 0 {
				itemLayout.RowEnd = itemLayout.RowStart - item.RowEnd
			} else if item.RowEnd > 0 {
				itemLayout.RowEnd = item.RowEnd
			} else {
				itemLayout.RowEnd = itemLayout.RowStart + 1
			}

			// Mark cells as occupied
			markOccupied(itemLayout.ColStart, itemLayout.ColEnd, itemLayout.RowStart, itemLayout.RowEnd)
			itemLayout = calculateItemLayout(itemLayout, layout)
			layout.Items = append(layout.Items, itemLayout)
		} else {
			// Auto-placement needed
			autoItems = append(autoItems, item)
		}
	}

	// Second pass: auto-place remaining items
	for _, item := range autoItems {
		itemLayout := &GridItemLayout{Item: item}

		// Determine span
		colSpan := 1
		if item.ColEnd < 0 {
			colSpan = -item.ColEnd
		} else if item.ColEnd > 0 && item.ColStart > 0 {
			colSpan = item.ColEnd - item.ColStart
		}

		rowSpan := 1
		if item.RowEnd < 0 {
			rowSpan = -item.RowEnd
		} else if item.RowEnd > 0 && item.RowStart > 0 {
			rowSpan = item.RowEnd - item.RowStart
		}

		// Find placement based on auto-flow
		if flowRow {
			// Row flow: fill rows left to right, top to bottom
			found := false
			maxRow := numRows
			if maxRow == 0 {
				maxRow = 1
			}

			// Expand grid as needed
			for r := 1; !found; r++ {
				for c := 1; c <= numCols-colSpan+1; c++ {
					if canPlace(c, c+colSpan, r, r+rowSpan) {
						itemLayout.ColStart = c
						itemLayout.ColEnd = c + colSpan
						itemLayout.RowStart = r
						itemLayout.RowEnd = r + rowSpan
						found = true
						break
					}
				}
				// Safety limit to prevent infinite loop
				if r > 1000 {
					itemLayout.ColStart = 1
					itemLayout.ColEnd = 1 + colSpan
					itemLayout.RowStart = 1
					itemLayout.RowEnd = 1 + rowSpan
					break
				}
			}
		} else {
			// Column flow: fill columns top to bottom, left to right
			found := false
			maxCol := numCols
			if maxCol == 0 {
				maxCol = 1
			}

			// Expand grid as needed
			for c := 1; !found; c++ {
				for r := 1; r <= numRows-rowSpan+1; r++ {
					if canPlace(c, c+colSpan, r, r+rowSpan) {
						itemLayout.ColStart = c
						itemLayout.ColEnd = c + colSpan
						itemLayout.RowStart = r
						itemLayout.RowEnd = r + rowSpan
						found = true
						break
					}
				}
				// Safety limit
				if c > 1000 {
					itemLayout.ColStart = 1
					itemLayout.ColEnd = 1 + colSpan
					itemLayout.RowStart = 1
					itemLayout.RowEnd = 1 + rowSpan
					break
				}
			}
		}

		// Dense packing: try to fill earlier cells
		if dense && numCols > 0 && numRows > 0 {
			if flowRow {
				for r := 1; r <= itemLayout.RowStart; r++ {
					for c := 1; c <= numCols-colSpan+1; c++ {
						if r == itemLayout.RowStart && c >= itemLayout.ColStart {
							break // already found this or later
						}
						if canPlace(c, c+colSpan, r, r+rowSpan) {
							itemLayout.ColStart = c
							itemLayout.ColEnd = c + colSpan
							itemLayout.RowStart = r
							itemLayout.RowEnd = r + rowSpan
							break
						}
					}
				}
			} else {
				for c := 1; c <= itemLayout.ColStart; c++ {
					for r := 1; r <= numRows-rowSpan+1; r++ {
						if c == itemLayout.ColStart && r >= itemLayout.RowStart {
							break
						}
						if canPlace(c, c+colSpan, r, r+rowSpan) {
							itemLayout.ColStart = c
							itemLayout.ColEnd = c + colSpan
							itemLayout.RowStart = r
							itemLayout.RowEnd = r + rowSpan
							break
						}
					}
				}
			}
		}

		// Mark cells and calculate layout
		markOccupied(itemLayout.ColStart, itemLayout.ColEnd, itemLayout.RowStart, itemLayout.RowEnd)
		itemLayout = calculateItemLayout(itemLayout, layout)
		layout.Items = append(layout.Items, itemLayout)
	}

	// Ensure grid has enough rows for the occupied cells
	maxRow := 0
	for key := range occupied {
		if key[1] > maxRow {
			maxRow = key[1]
		}
	}
	for len(layout.RowSizes) < maxRow {
		layout.RowSizes = append(layout.RowSizes, 0) // auto-sized implicit rows
	}

	return layout
}

// resolveTracks resolves track sizes to pixels
func resolveTracks(tracks []style.TrackSize, availableSpace, gap float64) []float64 {
	if len(tracks) == 0 {
		return []float64{availableSpace}
	}

	sizes := make([]float64, len(tracks))

	// First pass: resolve fixed and percentage sizes, count fr units
	var totalFr float64
	var usedSpace float64

	for i, track := range tracks {
		switch track.Type {
		case style.TrackFixed:
			sizes[i] = track.Value
			usedSpace += track.Value
		case style.TrackPercent:
			sizes[i] = (track.Value / 100.0) * availableSpace
			usedSpace += sizes[i]
		case style.TrackFr:
			totalFr += track.Value
		case style.TrackAuto:
			// Auto tracks get minimum size for now
			sizes[i] = 0
		case style.TrackMinMax:
			// Simplified minmax handling - use min for now
			if track.Min != nil && track.Min.Type == style.TrackFixed {
				sizes[i] = track.Min.Value
				usedSpace += track.Min.Value
			}
		case style.TrackFitContent:
			// Use the value as max
			sizes[i] = track.Value
			usedSpace += track.Value
		}
	}

	// Add gaps
	if len(tracks) > 1 {
		usedSpace += gap * float64(len(tracks)-1)
	}

	// Second pass: distribute remaining space to fr units
	remainingSpace := availableSpace - usedSpace
	if remainingSpace > 0 && totalFr > 0 {
		frSize := remainingSpace / totalFr
		for i, track := range tracks {
			if track.Type == style.TrackFr {
				sizes[i] = frSize * track.Value
			}
		}
	}

	return sizes
}

// calculateItemLayout calculates position and size for a grid item
func calculateItemLayout(itemLayout *GridItemLayout, layout *GridLayout) *GridItemLayout {
	grid := layout.Container

	// Calculate X position (column start)
	// Position includes: widths of all previous columns + gaps between them
	// Gap is added AFTER each column (except the last one)
	itemLayout.X = 0
	for i := 1; i < itemLayout.ColStart; i++ {
		if i-1 < len(layout.ColSizes) {
			itemLayout.X += layout.ColSizes[i-1]
		}
		// Add gap after each column except the last one before ColStart
		itemLayout.X += grid.GapCol
	}

	// Calculate Y position (row start)
	itemLayout.Y = 0
	for i := 1; i < itemLayout.RowStart; i++ {
		if i-1 < len(layout.RowSizes) {
			itemLayout.Y += layout.RowSizes[i-1]
		}
		// Add gap after each row except the last one before RowStart
		itemLayout.Y += grid.GapRow
	}

	// Calculate width (span columns)
	// Width includes: widths of all spanned columns + gaps between them
	itemLayout.Width = 0
	for i := itemLayout.ColStart; i < itemLayout.ColEnd && i-1 < len(layout.ColSizes); i++ {
		itemLayout.Width += layout.ColSizes[i-1]
		// Add gap between columns (after each except the last in span)
		if i < itemLayout.ColEnd-1 {
			itemLayout.Width += grid.GapCol
		}
	}

	// Calculate height (span rows)
	itemLayout.Height = 0
	for i := itemLayout.RowStart; i < itemLayout.RowEnd && i-1 < len(layout.RowSizes); i++ {
		itemLayout.Height += layout.RowSizes[i-1]
		// Add gap between rows (after each except the last in span)
		if i < itemLayout.RowEnd-1 {
			itemLayout.Height += grid.GapRow
		}
	}

	return itemLayout
}
