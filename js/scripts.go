package js

import (
	"strings"

	"github.com/psilva261/mycel"
	log "github.com/psilva261/mycel/logger"
	"github.com/psilva261/mycel/nodes"
	"golang.org/x/net/html"
)

func Srcs(doc *nodes.Node) (srcs []string) {
	srcs = make([]string, 0, 3)

	iterateJsElements(doc, func(src, inlineCode string) {
		if src = strings.TrimSpace(src); src != "" && !blocked(src) {
			srcs = append(srcs, src)
		}
	})

	return
}

func blocked(src string) bool {
	for _, s := range []string{
		"adsense",
		"adsystem",
		"adservice",
		"googletagservice",
		"googletagmanager",
		"script.ioam.de",
		"googlesyndication",
		"adserver",
		"nativeads",
		"prebid",
		".ads.",
		"google-analytics.com",
	} {
		if strings.Contains(src, s) {
			return true
		}
	}
	return false
}

func Scripts(doc *nodes.Node, downloads map[string]string) (codes []string) {
	codes = make([]string, 0, 3)

	iterateJsElements(doc, func(src, inlineCode string) {
		if strings.TrimSpace(inlineCode) != "" {
			codes = append(codes, inlineCode)
		} else if c, ok := downloads[src]; ok {
			codes = append(codes, c)
		}
	})

	return
}

func iterateJsElements(doc *nodes.Node, fn func(src string, inlineCode string)) {
	var f func(n *nodes.Node)
	f = func(n *nodes.Node) {
		if n.Type() == html.ElementNode && n.Data() == "script" {
			isJS := true
			src := ""

			for _, a := range n.DomSubtree.Attr {
				switch strings.ToLower(a.Key) {
				case "type":
					t, err := mycel.NewContentType(a.Val, nil)
					if err != nil {
						log.Printf("t: %v", err)
					}
					if a.Val == "" || t.IsJS() {
						isJS = true
					} else {
						isJS = false
					}
				case "src":
					src = a.Val
				}
			}

			if isJS {
				fn(src, n.ContentString(true))
			}
		}
		for _, c := range n.Children {
			f(c)
		}
	}

	f(doc)
}

func (js *JS) maybeExecuteScript(n *nodes.Node) {
	if n.Type() != html.ElementNode || n.Data() != "script" {
		return
	}

	isJS := true
	src := ""
	for _, a := range n.DomSubtree.Attr {
		switch strings.ToLower(a.Key) {
		case "type":
			t, err := mycel.NewContentType(a.Val, nil)
			if err == nil && a.Val != "" && !t.IsJS() {
				isJS = false
			}
		case "src":
			src = a.Val
		}
	}

	if !isJS {
		return
	}

	code := n.ContentString(true)
	if strings.TrimSpace(code) != "" {
		log.Infof("Executing dynamically inserted script: %d bytes", len(code))
		es5, err := transpile(code)
		if err != nil {
			log.Errorf("transpile error: %v", err)
			es5 = code
		}
		if _, err := js.Runtime.RunString(es5); err != nil {
			log.Errorf("Script execution error: %v", err)
		}
	} else if src != "" {
		log.Infof("External script detected (src=%s), not loading dynamically", src)
	}
}
