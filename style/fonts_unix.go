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

func (cs Map) FontFilename() (string, bool) {
	f := cs.preferedFontName([]string{"HelveticaNeue", "Helvetica"})
	if _, ok := availableFontSizes[f]; !ok {
		fss, err := fontSizes(f)
		if err != nil {
			log.Errorf("font sizes %v: %v", f, err)
		}
		availableFontSizes[f] = fss
	}
	// Font paths use ascent notation (e.g., "12a"), but FontSize() returns desired height.
	// Plan 9 fonts have ascent ≈ 0.63 * height, so we need to scale down the request.
	requestedSize := cs.FontSize() * 0.63
	s := matchClosestFontSize(requestedSize, availableFontSizes[f])

	return fmt.Sprintf("/tmp/mycelfont/"+f+"%va/font", s), true
}
