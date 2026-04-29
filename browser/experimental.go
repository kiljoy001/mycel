package browser

import (
	"fmt"
	"log"
	"time"

	"github.com/psilva261/mycel"
	"github.com/psilva261/mycel/js"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
)

func processJS2(f mycel.Fetcher, nt *nodes.Node, scripts ...string) (s *js.JS, resHtm string, changed bool, err error) {
	s, resHtm, changed, err = js.Start(f, nt, scripts...)
	if err != nil {
		return nil, "", false, fmt.Errorf("start: %w", err)
	}
	if s != nil {
		if b, ok := f.(*Browser); ok {
			s.OnSubmit = b.submit
			s.Width = style.WindowWidth
			s.Height = style.WindowHeight
			s.WorkerFactory = b.fs.WorkerFactory()

			// Start live layout update goroutine
			// Debounce layout updates to avoid layout storms when JS does many DOM changes
			go func() {
				var debounceTimer *time.Timer
				for range s.RelayoutChan {
					if debounceTimer != nil {
						debounceTimer.Stop()
					}
					debounceTimer = time.AfterFunc(50*time.Millisecond, func() {
						if !Headless && b.dui != nil && b.dui.Top.UI != nil {
							// Mark both layout and draw for full relayout
							b.dui.MarkLayout(b.dui.Top.UI)
							b.dui.MarkDraw(b.dui.Top.UI)
							b.dui.Render()
							log.Printf("Live layout update triggered by JavaScript")
						}
					})
				}
			}()
		}
		go s.RunEventLoop()
		s.CompleteLoading()
	}
	log.Printf("processJS: changed = %v", changed)
	return
}
