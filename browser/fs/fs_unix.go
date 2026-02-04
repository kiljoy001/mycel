//go:build !plan9

package fs

import (
	"github.com/knusbaum/go9p"
)

func post(name string, srv go9p.Srv) (err error) {
	return go9p.PostSrv(name, srv)
}
