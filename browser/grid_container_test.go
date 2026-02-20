package browser

import (
	"testing"

	"github.com/psilva261/mycel/style"
)

// TestGridContainer tests basic grid container creation
func TestGridContainer(t *testing.T) {
	tests := []struct {
		name              string
		cols              string
		rows              string
		wantColCount      int
		wantRowCount      int
		wantAutoFlow      string
	}{
		{
			name:         "simple fixed grid",
			cols:         "100px 200px 300px",
			rows:         "50px 100px",
			wantColCount: 3,
			wantRowCount: 2,
			wantAutoFlow: "row",
		},
		{
			name:         "fr units",
			cols:         "1fr 2fr 1fr",
			rows:         "auto auto auto",
			wantColCount: 3,
			wantRowCount: 3,
			wantAutoFlow: "row",
		},
		{
			name:         "minmax",
			cols:         "minmax(100px, 1fr) minmax(200px, 2fr)",
			rows:         "minmax(50px, auto)",
			wantColCount: 2,
			wantRowCount: 1,
			wantAutoFlow: "row",
		},
		{
			name:         "empty uses auto",
			cols:         "",
			rows:         "",
			wantColCount: 0,
			wantRowCount: 0,
			wantAutoFlow: "row",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create a minimal CSS map with grid properties
			cs := &style.Map{}
			cs.Declarations = make(map[string]style.Declaration)
			if tt.cols != "" {
				cs.Declarations["grid-template-columns"] = style.Declaration{
					Prop: "grid-template-columns",
					Val:  tt.cols,
				}
			}
			if tt.rows != "" {
				cs.Declarations["grid-template-rows"] = style.Declaration{
					Prop: "grid-template-rows",
					Val:  tt.rows,
				}
			}
			cs.Declarations["display"] = style.Declaration{
				Prop: "display",
				Val:  "grid",
			}

			// Parse track lists
			cols, err := style.ParseTrackList(cs.GridTemplateColumns(), cs)
			if err != nil && tt.cols != "" {
				t.Errorf("ParseTrackList(columns) error: %v", err)
			}
			rows, err := style.ParseTrackList(cs.GridTemplateRows(), cs)
			if err != nil && tt.rows != "" {
				t.Errorf("ParseTrackList(rows) error: %v", err)
			}

			if len(cols) != tt.wantColCount {
				t.Errorf("got %d columns, want %d", len(cols), tt.wantColCount)
			}
			if len(rows) != tt.wantRowCount {
				t.Errorf("got %d rows, want %d", len(rows), tt.wantRowCount)
			}
			if cs.GridAutoFlow() != tt.wantAutoFlow {
				t.Errorf("got auto-flow %q, want %q", cs.GridAutoFlow(), tt.wantAutoFlow)
			}
		})
	}
}

// TestGridItemPlacement tests grid item placement parsing
func TestGridItemPlacement(t *testing.T) {
	tests := []struct {
		name         string
		colStart     string
		colEnd       string
		rowStart     string
		rowEnd       string
		wantColStart int
		wantColEnd   int
		wantRowStart int
		wantRowEnd   int
	}{
		{
			name:         "auto placement",
			colStart:     "auto",
			colEnd:       "auto",
			rowStart:     "auto",
			rowEnd:       "auto",
			wantColStart: 0, // 0 means auto
			wantColEnd:   0,
			wantRowStart: 0,
			wantRowEnd:   0,
		},
		{
			name:         "explicit placement",
			colStart:     "1",
			colEnd:       "3",
			rowStart:     "2",
			rowEnd:       "4",
			wantColStart: 1,
			wantColEnd:   3,
			wantRowStart: 2,
			wantRowEnd:   4,
		},
		{
			name:         "span syntax",
			colStart:     "1",
			colEnd:       "span 2",
			rowStart:     "auto",
			rowEnd:       "auto",
			wantColStart: 1,
			wantColEnd:   -2, // negative indicates span
			wantRowStart: 0,
			wantRowEnd:   0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cs := &style.Map{}
			cs.Declarations = make(map[string]style.Declaration)
			cs.Declarations["grid-column-start"] = style.Declaration{
				Prop: "grid-column-start",
				Val:  tt.colStart,
			}
			cs.Declarations["grid-column-end"] = style.Declaration{
				Prop: "grid-column-end",
				Val:  tt.colEnd,
			}
			cs.Declarations["grid-row-start"] = style.Declaration{
				Prop: "grid-row-start",
				Val:  tt.rowStart,
			}
			cs.Declarations["grid-row-end"] = style.Declaration{
				Prop: "grid-row-end",
				Val:  tt.rowEnd,
			}

			colStart := parseGridLine(cs.GridColumnStart())
			colEnd := parseGridLine(cs.GridColumnEnd())
			rowStart := parseGridLine(cs.GridRowStart())
			rowEnd := parseGridLine(cs.GridRowEnd())

			if colStart != tt.wantColStart {
				t.Errorf("colStart: got %d, want %d", colStart, tt.wantColStart)
			}
			if colEnd != tt.wantColEnd {
				t.Errorf("colEnd: got %d, want %d", colEnd, tt.wantColEnd)
			}
			if rowStart != tt.wantRowStart {
				t.Errorf("rowStart: got %d, want %d", rowStart, tt.wantRowStart)
			}
			if rowEnd != tt.wantRowEnd {
				t.Errorf("rowEnd: got %d, want %d", rowEnd, tt.wantRowEnd)
			}
		})
	}
}

// TestGridColumnShorthand tests grid-column shorthand parsing
func TestGridColumnShorthand(t *testing.T) {
	tests := []struct {
		input        string
		wantStart    int
		wantEnd      int
	}{
		{"auto", 0, 0},
		{"1", 1, 0}, // end is auto when only start given
		{"1 / 3", 1, 3},
		{"2 / span 2", 2, -2},
		{"span 3", 0, -3}, // start is auto, end spans 3
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			start, end := parseGridLineShorthand(tt.input)
			if start != tt.wantStart {
				t.Errorf("start: got %d, want %d", start, tt.wantStart)
			}
			if end != tt.wantEnd {
				t.Errorf("end: got %d, want %d", end, tt.wantEnd)
			}
		})
	}
}

// TestGridGap tests gap parsing
func TestGridGap(t *testing.T) {
	tests := []struct {
		name     string
		gap      string
		wantRow  float64
		wantCol  float64
	}{
		{"single gap", "10px", 10, 10},
		{"row col gap", "10px 20px", 10, 20},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cs := &style.Map{}
			cs.Declarations = make(map[string]style.Declaration)
			cs.Declarations["gap"] = style.Declaration{
				Prop: "gap",
				Val:  tt.gap,
			}

			// Expand shorthand
			expanded := style.ExpandShorthand(style.Declaration{
				Prop: "gap",
				Val:  tt.gap,
			})

			for _, d := range expanded {
				cs.Declarations[d.Prop] = d
			}

			rowGap, hasRow := cs.RowGap()
			colGap, hasCol := cs.ColumnGap()

			if !hasRow || !hasCol {
				t.Errorf("gap not parsed correctly")
				return
			}
			if rowGap != tt.wantRow {
				t.Errorf("row gap: got %v, want %v", rowGap, tt.wantRow)
			}
			if colGap != tt.wantCol {
				t.Errorf("col gap: got %v, want %v", colGap, tt.wantCol)
			}
		})
	}
}

// TestTrackSizeResolve tests resolving track sizes to pixels
func TestTrackSizeResolve(t *testing.T) {
	containerWidth := 600.0
	_ = containerWidth // used for percentage resolution

	tests := []struct {
		name      string
		input     string
		wantSize  float64
	}{
		{"fixed px", "100px", 100},
		{"percentage", "50%", 300}, // 50% of 600
		{"fr unit", "1fr", 0},      // fr requires knowing other tracks, handled separately
		{"auto", "auto", 0},        // auto requires content measurement
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			track, err := style.ParseTrackSize(tt.input, nil)
			if err != nil {
				t.Errorf("ParseTrackSize error: %v", err)
				return
			}

			// For basic tracks, test the parsed values
			switch tt.name {
			case "fixed px":
				if track.Type != style.TrackFixed || track.Value != tt.wantSize {
					t.Errorf("got type=%v value=%v, want fixed %v", track.Type, track.Value, tt.wantSize)
				}
			case "percentage":
				if track.Type != style.TrackPercent || track.Value != 50 {
					t.Errorf("got type=%v value=%v, want percent 50", track.Type, track.Value)
				}
				// Test percentage resolution
				resolved := track.ResolvePercent(containerWidth)
				if resolved != tt.wantSize {
					t.Errorf("resolved: got %v, want %v", resolved, tt.wantSize)
				}
			case "fr unit":
				if track.Type != style.TrackFr || track.Value != 1 {
					t.Errorf("got type=%v value=%v, want fr 1", track.Type, track.Value)
				}
			case "auto":
				if track.Type != style.TrackAuto {
					t.Errorf("got type=%v, want auto", track.Type)
				}
			}
		})
	}
}