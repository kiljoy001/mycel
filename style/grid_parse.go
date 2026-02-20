package style

import (
	"fmt"
	"strconv"
	"strings"
)

// TrackType represents the type of a grid track size
type TrackType int

const (
	TrackFixed      TrackType = iota // Fixed size (e.g., 100px, 2em)
	TrackPercent                     // Percentage (e.g., 50%)
	TrackFr                          // Flexible (e.g., 1fr, 2fr)
	TrackAuto                        // Auto-sized
	TrackMinContent                  // min-content
	TrackMaxContent                  // max-content
	TrackMinMax                      // minmax(min, max)
	TrackFitContent                  // fit-content(size)
)

// RepeatType represents the type of repeat for auto-fit/auto-fill
type RepeatType int

const (
	RepeatNone     RepeatType = iota // No repeat
	RepeatFixed                       // repeat(N, ...)
	RepeatAutoFit                     // repeat(auto-fit, ...)
	RepeatAutoFill                    // repeat(auto-fill, ...)
)

// TrackSize represents a single grid track size
type TrackSize struct {
	Type       TrackType
	Value      float64     // For fixed, percent, fr
	Min        *TrackSize  // For minmax - nested min track
	Max        *TrackSize  // For minmax - nested max track
	RepeatType RepeatType  // For repeat(auto-fit/auto-fill)
	Repeat     int         // For fixed repeat count
}

// ParseTrackSize parses a single CSS Grid track size value
func ParseTrackSize(s string, cs *Map) (TrackSize, error) {
	s = strings.TrimSpace(s)
	s = strings.ToLower(s)

	// Handle auto
	if s == "auto" {
		return TrackSize{Type: TrackAuto}, nil
	}

	// Handle min-content / max-content
	if s == "min-content" {
		return TrackSize{Type: TrackMinContent}, nil
	}
	if s == "max-content" {
		return TrackSize{Type: TrackMaxContent}, nil
	}

	// Handle minmax()
	if strings.HasPrefix(s, "minmax(") {
		return parseMinMaxTrack(s, cs)
	}

	// Handle fit-content()
	if strings.HasPrefix(s, "fit-content(") {
		return parseFitContent(s, cs)
	}

	// Handle fr units
	if strings.HasSuffix(s, "fr") {
		valStr := strings.TrimSuffix(s, "fr")
		val, err := strconv.ParseFloat(strings.TrimSpace(valStr), 64)
		if err != nil {
			return TrackSize{}, fmt.Errorf("invalid fr value: %s", s)
		}
		return TrackSize{Type: TrackFr, Value: val}, nil
	}

	// Handle percentage
	if strings.HasSuffix(s, "%") {
		valStr := strings.TrimSuffix(s, "%")
		val, err := strconv.ParseFloat(strings.TrimSpace(valStr), 64)
		if err != nil {
			return TrackSize{}, fmt.Errorf("invalid percent value: %s", s)
		}
		return TrackSize{Type: TrackPercent, Value: val}, nil
	}

	// Handle fixed lengths (px, em, rem, etc.)
	val, _, err := ParseLength(cs, s)
	if err != nil {
		return TrackSize{}, fmt.Errorf("invalid track size: %s", s)
	}
	return TrackSize{Type: TrackFixed, Value: val}, nil
}

// parseMinMaxTrack parses minmax(min, max)
func parseMinMaxTrack(s string, cs *Map) (TrackSize, error) {
	// Extract content between parentheses
	if !strings.HasSuffix(s, ")") {
		return TrackSize{}, fmt.Errorf("invalid minmax syntax: %s", s)
	}
	content := s[7 : len(s)-1] // Remove "minmax(" (7 chars) and ")"

	// Split by comma, handling nested parentheses
	parts, err := splitByComma(content)
	if err != nil {
		return TrackSize{}, err
	}
	if len(parts) != 2 {
		return TrackSize{}, fmt.Errorf("minmax requires exactly 2 arguments, got %d", len(parts))
	}

	minTrack, err := ParseTrackSize(strings.TrimSpace(parts[0]), cs)
	if err != nil {
		return TrackSize{}, fmt.Errorf("invalid min track: %w", err)
	}

	maxTrack, err := ParseTrackSize(strings.TrimSpace(parts[1]), cs)
	if err != nil {
		return TrackSize{}, fmt.Errorf("invalid max track: %w", err)
	}

	return TrackSize{
		Type: TrackMinMax,
		Min:  &minTrack,
		Max:  &maxTrack,
	}, nil
}

// parseFitContent parses fit-content(size)
func parseFitContent(s string, cs *Map) (TrackSize, error) {
	if !strings.HasSuffix(s, ")") {
		return TrackSize{}, fmt.Errorf("invalid fit-content syntax: %s", s)
	}
	content := s[12 : len(s)-1] // Remove "fit-content(" (12 chars) and ")"

	val, _, err := ParseLength(cs, strings.TrimSpace(content))
	if err != nil {
		return TrackSize{}, fmt.Errorf("invalid fit-content size: %w", err)
	}

	return TrackSize{Type: TrackFitContent, Value: val}, nil
}

// ParseMinMax parses a minmax() value and returns min and max tracks separately
func ParseMinMax(s string, cs *Map) (min, max *TrackSize, err error) {
	ts, err := parseMinMaxTrack(s, cs)
	if err != nil {
		return nil, nil, err
	}
	return ts.Min, ts.Max, nil
}

// ParseTrackList parses a CSS Grid track list (e.g., "1fr 2fr 100px auto" or "repeat(3, 1fr)")
func ParseTrackList(s string, cs *Map) ([]TrackSize, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}

	// Check for repeat()
	if strings.HasPrefix(strings.ToLower(s), "repeat(") {
		return parseRepeatTrack(s, cs)
	}

	// Split by spaces, handling nested functions
	tokens, err := tokenizeTrackList(s)
	if err != nil {
		return nil, err
	}

	var tracks []TrackSize
	for _, token := range tokens {
		track, err := ParseTrackSize(token, cs)
		if err != nil {
			return nil, fmt.Errorf("invalid track %q: %w", token, err)
		}
		tracks = append(tracks, track)
	}

	return tracks, nil
}

// parseRepeatTrack parses repeat(N, ...) or repeat(auto-fit, ...) or repeat(auto-fill, ...)
func parseRepeatTrack(s string, cs *Map) ([]TrackSize, error) {
	if !strings.HasSuffix(s, ")") {
		return nil, fmt.Errorf("invalid repeat syntax: %s", s)
	}
	content := s[7 : len(s)-1] // Remove "repeat(" and ")"

	// Split by comma, handling nested parentheses
	parts, err := splitByComma(content)
	if err != nil {
		return nil, err
	}
	if len(parts) != 2 {
		return nil, fmt.Errorf("repeat requires exactly 2 arguments")
	}

	repeatArg := strings.TrimSpace(strings.ToLower(parts[0]))
	trackArg := strings.TrimSpace(parts[1])

	// Determine repeat type
	var repeatType RepeatType
	var repeatCount int

	switch repeatArg {
	case "auto-fit":
		repeatType = RepeatAutoFit
	case "auto-fill":
		repeatType = RepeatAutoFill
	default:
		// Try to parse as number
		count, err := strconv.Atoi(repeatArg)
		if err != nil {
			return nil, fmt.Errorf("invalid repeat count: %s", repeatArg)
		}
		repeatType = RepeatFixed
		repeatCount = count
	}

	// Parse the track(s) to repeat
	repeatTracks, err := ParseTrackList(trackArg, cs)
	if err != nil {
		return nil, fmt.Errorf("invalid repeat track: %w", err)
	}

	// For auto-fit/auto-fill, return a single track with the repeat info
	if repeatType == RepeatAutoFit || repeatType == RepeatAutoFill {
		if len(repeatTracks) != 1 {
			// Auto repeat only supports a single track (though it can be minmax)
			// Wrap multiple tracks as a pattern
			return []TrackSize{{
				Type:       repeatTracks[0].Type,
				Value:      repeatTracks[0].Value,
				Min:        repeatTracks[0].Min,
				Max:        repeatTracks[0].Max,
				RepeatType: repeatType,
			}}, nil
		}
		repeatTracks[0].RepeatType = repeatType
		return repeatTracks, nil
	}

	// For fixed repeat, expand the tracks
	var result []TrackSize
	for i := 0; i < repeatCount; i++ {
		result = append(result, repeatTracks...)
	}
	return result, nil
}

// tokenizeTrackList splits a track list by spaces, respecting parentheses
func tokenizeTrackList(s string) ([]string, error) {
	var tokens []string
	var current strings.Builder
	depth := 0

	for _, r := range s {
		switch r {
		case '(':
			depth++
			current.WriteRune(r)
		case ')':
			depth--
			current.WriteRune(r)
		case ' ', '\t':
			if depth > 0 {
				current.WriteRune(r)
			} else if current.Len() > 0 {
				tokens = append(tokens, current.String())
				current.Reset()
			}
		default:
			current.WriteRune(r)
		}
	}

	if depth != 0 {
		return nil, fmt.Errorf("unbalanced parentheses in track list")
	}

	if current.Len() > 0 {
		tokens = append(tokens, current.String())
	}

	return tokens, nil
}

// splitByComma splits by comma while respecting parentheses
func splitByComma(s string) ([]string, error) {
	var parts []string
	var current strings.Builder
	depth := 0

	for _, r := range s {
		switch r {
		case '(':
			depth++
			current.WriteRune(r)
		case ')':
			depth--
			current.WriteRune(r)
		case ',':
			if depth == 0 {
				parts = append(parts, strings.TrimSpace(current.String()))
				current.Reset()
			} else {
				current.WriteRune(r)
			}
		default:
			current.WriteRune(r)
		}
	}

	if depth != 0 {
		return nil, fmt.Errorf("unbalanced parentheses")
	}

	if current.Len() > 0 {
		parts = append(parts, strings.TrimSpace(current.String()))
	}

	return parts, nil
}

// ResolvePercent resolves a percentage track size to pixels
// For non-percent tracks, returns 0 (they need different handling)
func (ts TrackSize) ResolvePercent(containerSize float64) float64 {
	if ts.Type == TrackPercent {
		return (ts.Value / 100.0) * containerSize
	}
	return 0
}

// IsFr returns true if this is a flexible (fr) track
func (ts TrackSize) IsFr() bool {
	return ts.Type == TrackFr
}

// IsAuto returns true if this is an auto-sized track
func (ts TrackSize) IsAuto() bool {
	return ts.Type == TrackAuto
}

// IsFixed returns true if this is a fixed-size track (px, em, etc.)
func (ts TrackSize) IsFixed() bool {
	return ts.Type == TrackFixed
}

// IsPercent returns true if this is a percentage track
func (ts TrackSize) IsPercent() bool {
	return ts.Type == TrackPercent
}

// String returns the CSS representation of a TrackSize
func (ts TrackSize) String() string {
	switch ts.Type {
	case TrackFixed:
		return fmt.Sprintf("%gpx", ts.Value)
	case TrackPercent:
		return fmt.Sprintf("%g%%", ts.Value)
	case TrackFr:
		return fmt.Sprintf("%gfr", ts.Value)
	case TrackAuto:
		return "auto"
	case TrackMinContent:
		return "min-content"
	case TrackMaxContent:
		return "max-content"
	case TrackMinMax:
		minStr := "auto"
		maxStr := "auto"
		if ts.Min != nil {
			minStr = ts.Min.String()
		}
		if ts.Max != nil {
			maxStr = ts.Max.String()
		}
		return fmt.Sprintf("minmax(%s, %s)", minStr, maxStr)
	case TrackFitContent:
		return fmt.Sprintf("fit-content(%gpx)", ts.Value)
	default:
		return "auto"
	}
}