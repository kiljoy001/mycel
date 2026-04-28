package browser

import (
	"fmt"
	"log"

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
		}
		go s.RunEventLoop()
		s.CompleteLoading()
	}
	log.Printf("processJS: changed = %v", changed)
	return
}
