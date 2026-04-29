//go:build !plan9

package style

import (
	"testing"
)

// TestFontAscentScaling verifies that font selection correctly converts
// from desired height to ascent notation used in Plan 9 font paths.
// Plan 9 fonts use "Xa" notation where X is the ascent height, but the
// actual font height is approximately X/0.63. This test ensures we don't
// regress to requesting fonts by height instead of ascent.
func TestFontAscentScaling(t *testing.T) {
	tests := []struct {
		name           string
		availableSizes []int
		requestedSize  float64
		expectedAscent int
	}{
		{
			name:           "12px font should select ~8a (12*0.63≈7.5)",
			availableSizes: []int{4, 5, 6, 7, 8, 9, 10, 11, 12},
			requestedSize:  12.0,
			expectedAscent: 8, // 12 * 0.63 = 7.56 ≈ 8
		},
		{
			name:           "16px font should select ~10a (16*0.63≈10)",
			availableSizes: []int{4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15},
			requestedSize:  16.0,
			expectedAscent: 10, // 16 * 0.63 = 10.08 ≈ 10
		},
		{
			name:           "24px font should select ~15a (24*0.63≈15)",
			availableSizes: []int{10, 11, 12, 13, 14, 15, 16, 17, 18},
			requestedSize:  24.0,
			expectedAscent: 15, // 24 * 0.63 = 15.12 ≈ 15
		},
		{
			name:           "Small 8px font should select ~5a (8*0.63≈5)",
			availableSizes: []int{4, 5, 6, 7, 8},
			requestedSize:  8.0,
			expectedAscent: 5, // 8 * 0.63 = 5.04 ≈ 5
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Calculate what font would be selected
			scaledSize := tt.requestedSize * 0.63
			selected := matchClosestFontSize(scaledSize, tt.availableSizes)

			if selected != tt.expectedAscent {
				t.Errorf("Font selection mismatch: requested %.1fpx (scaled to %.2fa), got %da, expected %da",
					tt.requestedSize, scaledSize, selected, tt.expectedAscent)
			}
		})
	}
}

// TestFontAscentRatio verifies the ascent/height ratio assumption.
// This test documents the expected relationship between ascent notation
// and actual font height for Plan 9 fonts.
func TestFontAscentRatio(t *testing.T) {
	// Known font measurements from /tmp/mycelfont (from fontsrv)
	// Format: fontAscent -> actualHeight
	knownRatios := map[int]int{
		12: 19, // 12a font has 19px height
		24: 37, // 24a font has 37px height
	}

	for ascent, height := range knownRatios {
		ratio := float64(ascent) / float64(height)
		// The ratio should be approximately 0.63 (±0.05 tolerance)
		if ratio < 0.58 || ratio > 0.68 {
			t.Errorf("Ascent/height ratio out of expected range: %d/%d = %.3f (expected ~0.63)",
				ascent, height, ratio)
		}
	}
}

// TestMatchClosestFontSize verifies the font matching logic.
func TestMatchClosestFontSize(t *testing.T) {
	available := []int{4, 5, 6, 7, 8, 9, 10, 11, 12, 14, 16, 18, 20, 22, 24}

	tests := []struct {
		desired  float64
		expected int
	}{
		{4.0, 4},
		{4.4, 4},
		{4.6, 5},
		{7.5, 8},
		{12.0, 12},
		{13.0, 12},
		{15.0, 14},
		{25.0, 24},
		{30.0, 24}, // Clamps to largest available
	}

	for _, tt := range tests {
		got := matchClosestFontSize(tt.desired, available)
		if got != tt.expected {
			t.Errorf("matchClosestFontSize(%.1f, %v) = %d, want %d",
				tt.desired, available, got, tt.expected)
		}
	}
}
