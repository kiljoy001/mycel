package browser

import (
	"fmt"
	"log"

	"github.com/psilva261/mycel"
	"github.com/psilva261/mycel/js"
	"github.com/psilva261/mycel/nodes"
)

func processJS2(f mycel.Fetcher, nt *nodes.Node, scripts ...string) (s *js.JS, resHtm string, changed bool, err error) {
	s, resHtm, changed, err = js.Start(f, nt, scripts...)
	if err != nil {
		return nil, "", false, fmt.Errorf("start: %w", err)
	}
	log.Printf("processJS: changed = %v", changed)
	return
}
