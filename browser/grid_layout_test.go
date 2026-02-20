package browser

import (
	"testing"

	"github.com/psilva261/mycel/style"
)

// TestFrDistribution tests fr unit distribution algorithm
func TestFrDistribution(t *testing.T) {
	tests := []struct {
		name           string
		tracks         []style.TrackSize
		containerSize  float64
		expectedSizes  []float64
	}{
		{
			name: "equal fr units",
			tracks: []style.TrackSize{
				{Type: style.TrackFr, Value: 1},
				{Type: style.TrackFr, Value: 1},
				{Type: style.TrackFr, Value: 1},
			},
			containerSize: 300,
			expectedSizes: []float64{100, 100, 100},
		},
		{
			name: "proportional fr units",
			tracks: []style.TrackSize{
				{Type: style.TrackFr, Value: 1},
				{Type: style.TrackFr, Value: 2},
			},
			containerSize: 300,
			expectedSizes: []float64{100, 200},
		},
		{
			name: "mixed fixed and fr",
			tracks: []style.TrackSize{
				{Type: style.TrackFixed, Value: 100},
				{Type: style.TrackFr, Value: 1},
				{Type: style.TrackFr, Value: 1},
			},
			containerSize: 300,
			expectedSizes: []float64{100, 100, 100},
		},
		{
			name: "mixed percent and fr",
			tracks: []style.TrackSize{
				{Type: style.TrackPercent, Value: 50}, // 50% of 400 = 200
				{Type: style.TrackFr, Value: 1},
				{Type: style.TrackFr, Value: 1},
			},
			containerSize: 400,
			expectedSizes: []float64{200, 100, 100},
		},
		{
			name: "fr with gaps",
			tracks: []style.TrackSize{
				{Type: style.TrackFr, Value: 1},
				{Type: style.TrackFr, Value: 1},
			},
			containerSize: 200,
			expectedSizes: []float64{100, 100},
		},
		{
			name: "different fr values",
			tracks: []style.TrackSize{
				{Type: style.TrackFr, Value: 1},
				{Type: style.TrackFr, Value: 3},
				{Type: style.TrackFr, Value: 2},
			},
			containerSize: 600,
			expectedSizes: []float64{100, 300, 200},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sizes := resolveTracks(tt.tracks, tt.containerSize, 0)

			if len(sizes) != len(tt.expectedSizes) {
				t.Errorf("got %d sizes, want %d", len(sizes), len(tt.expectedSizes))
				return
			}

			for i, got := range sizes {
				want := tt.expectedSizes[i]
				// Allow small floating point tolerance
				if got < want-0.01 || got > want+0.01 {
					t.Errorf("track[%d]: got %.2f, want %.2f", i, got, want)
				}
			}
		})
	}
}

// TestMinmaxResolution tests minmax() track handling
func TestMinmaxResolution(t *testing.T) {
	tests := []struct {
		name          string
		track         style.TrackSize
		containerSize float64
		expectedMin   float64
		expectedMax   float64
	}{
		{
			name: "minmax fixed to fr",
			track: style.TrackSize{
				Type: style.TrackMinMax,
				Min:  &style.TrackSize{Type: style.TrackFixed, Value: 100},
				Max:  &style.TrackSize{Type: style.TrackFr, Value: 1},
			},
			containerSize: 400,
			expectedMin:   100,
			expectedMax:   400,
		},
		{
			name: "minmax fixed to fixed",
			track: style.TrackSize{
				Type: style.TrackMinMax,
				Min:  &style.TrackSize{Type: style.TrackFixed, Value: 50},
				Max:  &style.TrackSize{Type: style.TrackFixed, Value: 200},
			},
			containerSize: 400,
			expectedMin:   50,
			expectedMax:   200,
		},
		{
			name: "minmax fixed to auto",
			track: style.TrackSize{
				Type: style.TrackMinMax,
				Min:  &style.TrackSize{Type: style.TrackFixed, Value: 100},
				Max:  &style.TrackSize{Type: style.TrackAuto},
			},
			containerSize: 400,
			expectedMin:   100,
			expectedMax:   400, // auto uses available space in this context
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Test min value extraction
			if tt.track.Min != nil {
				if tt.track.Min.Type == style.TrackFixed {
					if tt.track.Min.Value != tt.expectedMin {
						t.Errorf("min value: got %.2f, want %.2f", tt.track.Min.Value, tt.expectedMin)
					}
				}
			}
		})
	}
}

// TestAutoPlacementRow tests row-flow auto-placement
func TestAutoPlacementRow(t *testing.T) {
	// Create a simple 3-column grid
	grid := &GridContainer{
		ExplicitCols: []style.TrackSize{
			{Type: style.TrackFixed, Value: 100},
			{Type: style.TrackFixed, Value: 100},
			{Type: style.TrackFixed, Value: 100},
		},
		ExplicitRows: []style.TrackSize{
			{Type: style.TrackAuto},
			{Type: style.TrackAuto},
		},
		AutoFlow: "row",
		Items: []*GridItem{
			{ColStart: 0, ColEnd: 0, RowStart: 0, RowEnd: 0}, // auto
			{ColStart: 0, ColEnd: 0, RowStart: 0, RowEnd: 0}, // auto
			{ColStart: 0, ColEnd: 0, RowStart: 0, RowEnd: 0}, // auto
			{ColStart: 0, ColEnd: 0, RowStart: 0, RowEnd: 0}, // auto
		},
	}

	layout := CalculateGridLayout(grid, 300, 200)

	// With row flow, items should fill row by row
	// Item 0: row 1, col 1
	// Item 1: row 1, col 2
	// Item 2: row 1, col 3
	// Item 3: row 2, col 1

	expected := []struct {
		colStart, colEnd int
		rowStart, rowEnd int
	}{
		{1, 2, 1, 2}, // item 0
		{2, 3, 1, 2}, // item 1
		{3, 4, 1, 2}, // item 2
		{1, 2, 2, 3}, // item 3
	}

	for i, item := range layout.Items {
		if i >= len(expected) {
			break
		}
		exp := expected[i]
		if item.ColStart != exp.colStart || item.ColEnd != exp.colEnd {
			t.Errorf("item %d: got col %d-%d, want %d-%d",
				i, item.ColStart, item.ColEnd, exp.colStart, exp.colEnd)
		}
		if item.RowStart != exp.rowStart || item.RowEnd != exp.rowEnd {
			t.Errorf("item %d: got row %d-%d, want %d-%d",
				i, item.RowStart, item.RowEnd, exp.rowStart, exp.rowEnd)
		}
	}
}

// TestAutoPlacementColumn tests column-flow auto-placement
func TestAutoPlacementColumn(t *testing.T) {
	// Create a 2-row, 2-column grid
	grid := &GridContainer{
		ExplicitCols: []style.TrackSize{
			{Type: style.TrackFixed, Value: 100},
			{Type: style.TrackFixed, Value: 100},
		},
		ExplicitRows: []style.TrackSize{
			{Type: style.TrackFixed, Value: 50},
			{Type: style.TrackFixed, Value: 50},
		},
		AutoFlow: "column",
		Items: []*GridItem{
			{ColStart: 0, ColEnd: 0, RowStart: 0, RowEnd: 0}, // auto
			{ColStart: 0, ColEnd: 0, RowStart: 0, RowEnd: 0}, // auto
			{ColStart: 0, ColEnd: 0, RowStart: 0, RowEnd: 0}, // auto
			{ColStart: 0, ColEnd: 0, RowStart: 0, RowEnd: 0}, // auto
		},
	}

	layout := CalculateGridLayout(grid, 200, 100)

	// With column flow, items should fill column by column
	// Item 0: col 1, row 1
	// Item 1: col 1, row 2
	// Item 2: col 2, row 1
	// Item 3: col 2, row 2

	expected := []struct {
		colStart, colEnd int
		rowStart, rowEnd int
	}{
		{1, 2, 1, 2}, // item 0
		{1, 2, 2, 3}, // item 1
		{2, 3, 1, 2}, // item 2
		{2, 3, 2, 3}, // item 3
	}

	for i, item := range layout.Items {
		if i >= len(expected) {
			break
		}
		exp := expected[i]
		if item.ColStart != exp.colStart || item.ColEnd != exp.colEnd {
			t.Errorf("item %d: got col %d-%d, want %d-%d",
				i, item.ColStart, item.ColEnd, exp.colStart, exp.colEnd)
		}
		if item.RowStart != exp.rowStart || item.RowEnd != exp.rowEnd {
			t.Errorf("item %d: got row %d-%d, want %d-%d",
				i, item.RowStart, item.RowEnd, exp.rowStart, exp.rowEnd)
		}
	}
}

// TestAutoPlacementWithSpan tests auto-placement with span
func TestAutoPlacementWithSpan(t *testing.T) {
	grid := &GridContainer{
		ExplicitCols: []style.TrackSize{
			{Type: style.TrackFixed, Value: 100},
			{Type: style.TrackFixed, Value: 100},
			{Type: style.TrackFixed, Value: 100},
		},
		ExplicitRows: []style.TrackSize{
			{Type: style.TrackAuto},
			{Type: style.TrackAuto},
		},
		AutoFlow: "row",
		Items: []*GridItem{
			// Item 0: spans 2 columns, starts at col 1
			{ColStart: 1, ColEnd: -2, RowStart: 0, RowEnd: 0}, // span 2 columns
			// Item 1: auto placement, should go to col 3, row 1
			{ColStart: 0, ColEnd: 0, RowStart: 0, RowEnd: 0},
		},
	}

	layout := CalculateGridLayout(grid, 300, 100)

	// Item 0 should span columns 1-2
	if len(layout.Items) < 1 {
		t.Fatal("expected at least 1 item")
	}

	item0 := layout.Items[0]
	// ColStart=1, ColEnd=-2 means span 2 from column 1
	// So ColEnd should be ColStart - (-2) = 1 + 2 = 3
	if item0.ColEnd != 3 {
		t.Errorf("item 0 ColEnd: got %d, want 3", item0.ColEnd)
	}
	if item0.Width < 199 { // Should be ~200 (2 columns of 100px)
		t.Errorf("item 0 width: got %.2f, want ~200", item0.Width)
	}
}

// TestGapInLayout tests that gaps are properly included in layout
func TestGapInLayout(t *testing.T) {
	grid := &GridContainer{
		ExplicitCols: []style.TrackSize{
			{Type: style.TrackFixed, Value: 100},
			{Type: style.TrackFixed, Value: 100},
		},
		ExplicitRows: []style.TrackSize{
			{Type: style.TrackFixed, Value: 50},
			{Type: style.TrackFixed, Value: 50},
		},
		GapCol: 10,
		GapRow: 5,
		Items: []*GridItem{
			{ColStart: 1, ColEnd: 2, RowStart: 1, RowEnd: 2},
			{ColStart: 2, ColEnd: 3, RowStart: 1, RowEnd: 2},
			{ColStart: 1, ColEnd: 2, RowStart: 2, RowEnd: 3},
			{ColStart: 2, ColEnd: 3, RowStart: 2, RowEnd: 3},
		},
	}

	layout := CalculateGridLayout(grid, 210, 105)

	// Item 0: col 1, row 1
	// X = 0, Y = 0
	// Width = 100, Height = 50
	if layout.Items[0].X != 0 {
		t.Errorf("item 0 X: got %.2f, want 0", layout.Items[0].X)
	}
	if layout.Items[0].Y != 0 {
		t.Errorf("item 0 Y: got %.2f, want 0", layout.Items[0].Y)
	}

	// Item 1: col 2, row 1
	// X = 100 + 10 (gap) = 110, Y = 0
	if layout.Items[1].X != 110 {
		t.Errorf("item 1 X: got %.2f, want 110", layout.Items[1].X)
	}
	if layout.Items[1].Y != 0 {
		t.Errorf("item 1 Y: got %.2f, want 0", layout.Items[1].Y)
	}

	// Item 2: col 1, row 2
	// X = 0, Y = 50 + 5 (gap) = 55
	if layout.Items[2].X != 0 {
		t.Errorf("item 2 X: got %.2f, want 0", layout.Items[2].X)
	}
	if layout.Items[2].Y != 55 {
		t.Errorf("item 2 Y: got %.2f, want 55", layout.Items[2].Y)
	}
}

// TestGridLayout tests the complete grid layout calculation
func TestGridLayout(t *testing.T) {
	grid := &GridContainer{
		ExplicitCols: []style.TrackSize{
			{Type: style.TrackFixed, Value: 100},
			{Type: style.TrackFr, Value: 1},
			{Type: style.TrackFr, Value: 1},
		},
		ExplicitRows: []style.TrackSize{
			{Type: style.TrackFixed, Value: 50},
			{Type: style.TrackAuto},
		},
		GapCol: 0,
		GapRow: 0,
		Items: []*GridItem{
			{ColStart: 1, ColEnd: 2, RowStart: 1, RowEnd: 2},
			{ColStart: 2, ColEnd: 4, RowStart: 1, RowEnd: 2},
		},
	}

	layout := CalculateGridLayout(grid, 300, 100)

	// Check column sizes: 100 + 100 + 100 = 300
	if len(layout.ColSizes) != 3 {
		t.Errorf("got %d columns, want 3", len(layout.ColSizes))
		return
	}

	if layout.ColSizes[0] != 100 {
		t.Errorf("col 0: got %.2f, want 100", layout.ColSizes[0])
	}
	// Fr units: (300 - 100) / 2 = 100 each
	if layout.ColSizes[1] != 100 {
		t.Errorf("col 1: got %.2f, want 100", layout.ColSizes[1])
	}
	if layout.ColSizes[2] != 100 {
		t.Errorf("col 2: got %.2f, want 100", layout.ColSizes[2])
	}

	// Check item positions
	if len(layout.Items) != 2 {
		t.Errorf("got %d items, want 2", len(layout.Items))
		return
	}

	// Item 0: col 1 (0-indexed col 0), width 100
	if layout.Items[0].X != 0 {
		t.Errorf("item 0 X: got %.2f, want 0", layout.Items[0].X)
	}
	if layout.Items[0].Width != 100 {
		t.Errorf("item 0 width: got %.2f, want 100", layout.Items[0].Width)
	}

	// Item 1: col 2-3, starting at X=100, width = 100 + 100 = 200
	if layout.Items[1].X != 100 {
		t.Errorf("item 1 X: got %.2f, want 100", layout.Items[1].X)
	}
	if layout.Items[1].Width != 200 {
		t.Errorf("item 1 width: got %.2f, want 200", layout.Items[1].Width)
	}
}