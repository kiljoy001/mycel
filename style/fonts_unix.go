//go:build !plan9

package style

import (
	"fmt"
	"github.com/psilva261/mycel/logger"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

var availableFontSizes = make(map[string][]int)
var fontsrvOnce sync.Once
var fontsrvErr error

func ensureFontsrv() {
	fontsrvOnce.Do(func() {
		if _, err := os.Stat("/tmp/mycelfont/Arimo"); os.IsNotExist(err) {
			if err := os.MkdirAll("/tmp/mycelfont", 0755); err != nil {
				fontsrvErr = fmt.Errorf("mkdir /tmp/mycelfont: %v", err)
				return
			}
			cmd := exec.Command("fontsrv", "-m", "/tmp/mycelfont", "-s", "font")
			cmd.Stdout = nil
			cmd.Stderr = nil
			if err := cmd.Start(); err != nil {
				fontsrvErr = fmt.Errorf("fontsrv: %v", err)
				return
			}
			for i := 0; i < 20; i++ {
				if _, err := os.Stat("/tmp/mycelfont/Arimo"); err == nil {
					return
				}
				// Give fontsrv time to populate the directory
			}
		}
	})
}

func initFontserver() {
	ensureFontsrv()
	buf, err := exec.Command("fontsrv", "-p", ".").Output()
	if err == nil {
		availableFontNames = strings.Split(string(buf), "\n")
	} else {
		log.Printf("exec fontsrv: %v", err)
	}
}

func fontSizes(fontName string) (fss []int, err error) {
	re := regexp.MustCompile(`^(\d+)$`)
	fss = make([]int, 0, 20)

	buf, err := exec.Command("fontsrv", "-p", fontName).Output()
	if err != nil {
		return
	}
	for _, s := range strings.Split(string(buf), "\n") {
		s = strings.TrimSpace(s)
		s = strings.TrimSuffix(s, "/")
		if !re.MatchString(s) {
			continue
		}
		fs, err := strconv.Atoi(s)
		if err != nil {
			log.Errorf("%v: %v", fs, err)
		}
		fss = append(fss, fs)
	}

	return
}

// webFontToLocal maps common web font names to locally available fontsrv fonts.
// LiberationSans ≈ Arial/Helvetica, LiberationSerif ≈ Times, LiberationMono ≈ Courier.
var webFontToLocal = map[string]string{
	// Sans-serif
	"arial":           "LiberationSans",
	"helvetica":       "LiberationSans",
	"helveticaneue":   "LiberationSans",
	"verdana":         "DejaVuSans",
	"tahoma":          "LiberationSans",
	"trebuchet ms":    "LiberationSans",
	"impact":          "LiberationSans",
	"sans-serif":      "Arimo",
	"roboto":          "Arimo",
	"open sans":       "LiberationSans",
	"lato":            "LiberationSans",
	"montserrat":      "LiberationSans",
	"source sans pro": "LiberationSans",
	"noto sans":       "DejaVuSans",
	"ubuntu":          "LiberationSans",
	"calibri":         "Carlito",
	// Serif
	"times":           "LiberationSerif",
	"times new roman": "LiberationSerif",
	"georgia":         "DejaVuSerif",
	"palatino":        "DejaVuSerif",
	"garamond":        "LiberationSerif",
	"serif":           "LiberationSerif",
	"merriweather":    "LiberationSerif",
	"playfair display": "LiberationSerif",
	"noto serif":      "DejaVuSerif",
	"cambria":         "Caladea",
	// Monospace
	"courier":          "LiberationMono",
	"courier new":      "LiberationMono",
	"lucida console":   "DejaVuSansMono",
	"monospace":        "LiberationMono",
	"consolas":         "LiberationMono",
	"source code pro":  "LiberationMono",
	"monaco":           "DejaVuSansMono",
	"menlo":            "DejaVuSansMono",
	// Comic
	"comic sans ms": "ComicNeue-Regular",
}

// resolveFontFamily returns the best locally available font for a CSS font-family value.
func resolveFontFamily(cssFamilies string) string {
	// CSS font-family is a comma-separated list of preferences.
	families := strings.Split(cssFamilies, ",")
	for _, fam := range families {
		fam = strings.TrimSpace(fam)
		fam = strings.Trim(fam, `"'`)
		key := strings.ToLower(fam)
		if local, ok := webFontToLocal[key]; ok {
			return local
		}
	}
	// Default to Arimo (similar to Arial/Helvetica)
	return "Arimo"
}

func (cs Map) FontFilename() (string, bool) {
	// Read declared font-family from CSS and map to a local font.
	cssFamilies := cs.Css("font-family")
	var base string
	if cssFamilies != "" {
		base = resolveFontFamily(cssFamilies)
	} else {
		base = "Arimo"
	}

	// Select variant based on font-weight and font-style.
	bold := cs.Css("font-weight") == "bold" || cs.Css("font-weight") == "700" ||
		cs.Css("font-weight") == "800" || cs.Css("font-weight") == "900" ||
		cs.Css("font-weight") == "bolder"
	italic := cs.Css("font-style") == "italic" || cs.Css("font-style") == "oblique"

	f := base
	switch {
	case bold && italic:
		if v := cs.preferedFontName([]string{base + "-BoldItalic", base + "-Bold"}); v != base {
			f = v
		}
	case bold:
		if v := cs.preferedFontName([]string{base + "-Bold"}); v != base {
			f = v
		}
	case italic:
		if v := cs.preferedFontName([]string{base + "-Italic"}); v != base {
			f = v
		}
	default:
		if v := cs.preferedFontName([]string{base + "-Regular", base}); v != "" {
			f = v
		}
	}

	if _, ok := availableFontSizes[f]; !ok {
		fss, err := fontSizes(f)
		if err != nil {
			// Fall back to base font sizes
			if _, ok2 := availableFontSizes[base]; !ok2 {
				if bfss, berr := fontSizes(base); berr == nil {
					availableFontSizes[base] = bfss
				}
			}
			availableFontSizes[f] = availableFontSizes[base]
		} else {
			availableFontSizes[f] = fss
		}
	}

	requestedSize := cs.FontSize()
	s := matchClosestFontSize(requestedSize, availableFontSizes[f])

	return fmt.Sprintf("/tmp/mycelfont/"+f+"%va/font", s), true
}
