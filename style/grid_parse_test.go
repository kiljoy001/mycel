package style

import (
	"testing"
)

// TestTrackSizeTypes tests parsing of individual track size values
func TestTrackSizeTypes(t *testing.T) {
	tests := []struct {
		input       string
		wantType    TrackType
		wantVal     float64
		wantMinType TrackType
		wantMinVal  float64
		wantMaxType TrackType
		wantMaxVal  float64
	}{
		// Fixed sizes
		{"100px", TrackFixed, 100, TrackAuto, 0, TrackAuto, 0},
		{"200px", TrackFixed, 200, TrackAuto, 0, TrackAuto, 0},
		{"50%", TrackPercent, 50, TrackAuto, 0, TrackAuto, 0},
		{"1em", TrackFixed, 12, TrackAuto, 0, TrackAuto, 0}, // default font size

		// Flexible sizes
		{"1fr", TrackFr, 1, TrackAuto, 0, TrackAuto, 0},
		{"2fr", TrackFr, 2, TrackAuto, 0, TrackAuto, 0},
		{"0.5fr", TrackFr, 0.5, TrackAuto, 0, TrackAuto, 0},

		// Auto
		{"auto", TrackAuto, 0, TrackAuto, 0, TrackAuto, 0},

		// min-content / max-content
		{"min-content", TrackMinContent, 0, TrackAuto, 0, TrackAuto, 0},
		{"max-content", TrackMaxContent, 0, TrackAuto, 0, TrackAuto, 0},

		// minmax
		{"minmax(100px, 1fr)", TrackMinMax, 0, TrackFixed, 100, TrackFr, 1},
		{"minmax(auto, 2fr)", TrackMinMax, 0, TrackAuto, 0, TrackFr, 2},

		// fit-content
		{"fit-content(200px)", TrackFitContent, 200, TrackAuto, 0, TrackAuto, 0},
	}

	for _, tt := range tests {
		ts, err := ParseTrackSize(tt.input, nil)
		if err != nil {
			t.Errorf("ParseTrackSize(%q) error: %v", tt.input, err)
			continue
		}
		if ts.Type != tt.wantType {
			t.Errorf("ParseTrackSize(%q).Type = %v, want %v", tt.input, ts.Type, tt.wantType)
		}
		if ts.Type == TrackFixed || ts.Type == TrackPercent || ts.Type == TrackFr {
			if ts.Value != tt.wantVal {
				t.Errorf("ParseTrackSize(%q).Value = %v, want %v", tt.input, ts.Value, tt.wantVal)
			}
		}
		if ts.Type == TrackMinMax {
			if ts.Min == nil {
				t.Errorf("ParseTrackSize(%q).Min is nil", tt.input)
			} else if ts.Min.Type != tt.wantMinType {
				t.Errorf("ParseTrackSize(%q).Min.Type = %v, want %v", tt.input, ts.Min.Type, tt.wantMinType)
			}
			if ts.Max == nil {
				t.Errorf("ParseTrackSize(%q).Max is nil", tt.input)
			} else if ts.Max.Type != tt.wantMaxType {
				t.Errorf("ParseTrackSize(%q).Max.Type = %v, want %v", tt.input, ts.Max.Type, tt.wantMaxType)
			}
		}
	}
}

// TestParseTrackList tests parsing a full track list
func TestParseTrackList(t *testing.T) {
	tests := []struct {
		input      string
		wantCount  int
		wantTypes  []TrackType
		wantValues []float64
	}{
		{
			input:      "100px 200px 300px",
			wantCount:  3,
			wantTypes:  []TrackType{TrackFixed, TrackFixed, TrackFixed},
			wantValues: []float64{100, 200, 300},
		},
		{
			input:      "1fr 2fr 1fr",
			wantCount:  3,
			wantTypes:  []TrackType{TrackFr, TrackFr, TrackFr},
			wantValues: []float64{1, 2, 1},
		},
		{
			input:      "200px 1fr auto",
			wantCount:  3,
			wantTypes:  []TrackType{TrackFixed, TrackFr, TrackAuto},
			wantValues: []float64{200, 1, 0},
		},
		{
			input:      "repeat(3, 1fr)",
			wantCount:  3,
			wantTypes:  []TrackType{TrackFr, TrackFr, TrackFr},
			wantValues: []float64{1, 1, 1},
		},
		{
			input:      "repeat(2, 100px 1fr)",
			wantCount:  4,
			wantTypes:  []TrackType{TrackFixed, TrackFr, TrackFixed, TrackFr},
			wantValues: []float64{100, 1, 100, 1},
		},
		{
			input:      "100px minmax(50px, 1fr) auto",
			wantCount:  3,
			wantTypes:  []TrackType{TrackFixed, TrackMinMax, TrackAuto},
		},
	}

	for _, tt := range tests {
		tracks, err := ParseTrackList(tt.input, nil)
		if err != nil {
			t.Errorf("ParseTrackList(%q) error: %v", tt.input, err)
			continue
		}
		if len(tracks) != tt.wantCount {
			t.Errorf("ParseTrackList(%q) got %d tracks, want %d", tt.input, len(tracks), tt.wantCount)
			continue
		}
		if tt.wantTypes != nil {
			for i, want := range tt.wantTypes {
				if tracks[i].Type != want {
					t.Errorf("ParseTrackList(%q)[%d].Type = %v, want %v", tt.input, i, tracks[i].Type, want)
				}
			}
		}
		if tt.wantValues != nil {
			for i, want := range tt.wantValues {
				if tracks[i].Value != want {
					t.Errorf("ParseTrackList(%q)[%d].Value = %v, want %v", tt.input, i, tracks[i].Value, want)
				}
			}
		}
	}
}

// TestRepeatAuto tests repeat(auto-fit, ...) and repeat(auto-fill, ...)
func TestRepeatAuto(t *testing.T) {
	tests := []struct {
		input       string
		wantRepeat  RepeatType
		wantTrack   TrackType
		wantValue   float64
	}{
		{"repeat(auto-fit, 100px)", RepeatAutoFit, TrackFixed, 100},
		{"repeat(auto-fill, 1fr)", RepeatAutoFill, TrackFr, 1},
		{"repeat(auto-fit, minmax(100px, 1fr))", RepeatAutoFit, TrackMinMax, 0},
	}

	for _, tt := range tests {
		tracks, err := ParseTrackList(tt.input, nil)
		if err != nil {
			t.Errorf("ParseTrackList(%q) error: %v", tt.input, err)
			continue
		}
		if len(tracks) != 1 {
			t.Errorf("ParseTrackList(%q) got %d tracks, want 1 (auto repeat)", tt.input, len(tracks))
			continue
		}
		if tracks[0].RepeatType != tt.wantRepeat {
			t.Errorf("ParseTrackList(%q).RepeatType = %v, want %v", tt.input, tracks[0].RepeatType, tt.wantRepeat)
		}
		if tracks[0].Type != tt.wantTrack {
			t.Errorf("ParseTrackList(%q).Type = %v, want %v", tt.input, tracks[0].Type, tt.wantTrack)
		}
	}
}

// TestMinMaxParsing tests minmax() function parsing
func TestMinMaxParsing(t *testing.T) {
	tests := []struct {
		input   string
		wantMin TrackSize
		wantMax TrackSize
	}{
		{
			input:   "minmax(100px, 1fr)",
			wantMin: TrackSize{Type: TrackFixed, Value: 100},
			wantMax: TrackSize{Type: TrackFr, Value: 1},
		},
		{
			input:   "minmax(auto, 2fr)",
			wantMin: TrackSize{Type: TrackAuto},
			wantMax: TrackSize{Type: TrackFr, Value: 2},
		},
		{
			input:   "minmax(min-content, max-content)",
			wantMin: TrackSize{Type: TrackMinContent},
			wantMax: TrackSize{Type: TrackMaxContent},
		},
		{
			input:   "minmax(50%, 100px)",
			wantMin: TrackSize{Type: TrackPercent, Value: 50},
			wantMax: TrackSize{Type: TrackFixed, Value: 100},
		},
	}

	for _, tt := range tests {
		min, max, err := ParseMinMax(tt.input, nil)
		if err != nil {
			t.Errorf("ParseMinMax(%q) error: %v", tt.input, err)
			continue
		}
		if min == nil {
			t.Errorf("ParseMinMax(%q) min is nil", tt.input)
			continue
		}
		if max == nil {
			t.Errorf("ParseMinMax(%q) max is nil", tt.input)
			continue
		}
		if min.Type != tt.wantMin.Type {
			t.Errorf("ParseMinMax(%q) min.Type = %v, want %v", tt.input, min.Type, tt.wantMin.Type)
		}
		if min.Value != tt.wantMin.Value {
			t.Errorf("ParseMinMax(%q) min.Value = %v, want %v", tt.input, min.Value, tt.wantMin.Value)
		}
		if max.Type != tt.wantMax.Type {
			t.Errorf("ParseMinMax(%q) max.Type = %v, want %v", tt.input, max.Type, tt.wantMax.Type)
		}
		if max.Value != tt.wantMax.Value {
			t.Errorf("ParseMinMax(%q) max.Value = %v, want %v", tt.input, max.Value, tt.wantMax.Value)
		}
	}
}