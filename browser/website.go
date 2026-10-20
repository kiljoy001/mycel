package browser

import (
	"github.com/mjl-/duit"
	"github.com/psilva261/mycel"
	"github.com/psilva261/mycel/browser/duitx"

	//"github.com/psilva261/mycel/browser/fs"
	"net/url"
	"strings"

	"github.com/psilva261/mycel/js"
	log "github.com/psilva261/mycel/logger"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
	"golang.org/x/text/encoding"
)

const (
	InitialLayout = iota
	ClickRelayout
)

type Website struct {
	b    *Browser
	csss []string // CSS sources kept for live relayout
	duit.UI
	mycel.ContentType
}

// Relayout rebuilds the duit UI tree from the current live DOM state without
// re-running JS or re-fetching resources. This is the equivalent of Ladybird's
// "update_the_rendering" step triggered after JS DOM mutations.
func (w *Website) Relayout() {
	if w.b.js == nil {
		return
	}
	// Get the root node the JS engine is operating on.
	root := w.b.js.Root
	if root == nil {
		return
	}

	// Serialize the current live DOM state (includes all JS mutations).
	htm, err := root.Serialized()
	if err != nil {
		log.Errorf("Relayout: serialize: %v", err)
		return
	}

	// Re-parse with existing CSS — no JS re-execution.
	doc, err := html.ParseWithOptions(
		strings.NewReader(htm),
		html.ParseOptionEnableScripting(ExperimentalJsInsecure),
	)
	if err != nil {
		log.Errorf("Relayout: parse: %v", err)
		return
	}

	nodeMap := make(map[*html.Node]style.Map)
	for _, css := range w.csss {
		nm, err := style.FetchNodeMap(doc, css)
		if err == nil {
			style.MergeNodeMaps(nodeMap, nm)
		}
	}

	body := grep(doc, "body")
	if body == nil {
		return
	}

	nt := nodes.NewNodeTree(body, style.Map{}, nodeMap, &nodes.Node{})

	var scroller *duitx.Scroll
	var rootUI duit.UI
	if nt.Style().IsGrid() {
		rootUI = NewGridBox(w.b, nt)
	} else {
		rootUI = NewFlexBox(w.b, nt)
	}
	scroller = duitx.NewScroll(dui, rootUI)
	w.UI = scroller
	w.b.fs.SetDOM(nt)
	log.Printf("Relayout done")
}

func (w *Website) layout(f mycel.Fetcher, htm string, layouting int) {
	defer func() {
		w.b.StatusCh <- ""
	}()
	pass := func(htm string, csss ...string) (*html.Node, map[*html.Node]style.Map) {
		if f.Ctx().Err() != nil {
			return nil, nil
		}

		if debugPrintHtml {
			log.Printf("%v\n", htm)
		}

		var doc *html.Node
		var err error
		doc, err = html.ParseWithOptions(
			strings.NewReader(htm),
			html.ParseOptionEnableScripting(ExperimentalJsInsecure),
		)
		if err != nil {
			panic(err.Error())
		}

		log.Printf("Retrieving CSS Rules...")
		var cssSize int
		nodeMap := make(map[*html.Node]style.Map)
		for i, css := range csss {

			log.Printf("CSS size %v kB", cssSize/1024)

			nm, err := style.FetchNodeMap(doc, css)
			if err == nil {
				if debugPrintHtml {
					log.Printf("%v", nm)
				}
				style.MergeNodeMaps(nodeMap, nm)
			} else {
				log.Errorf("%v/css/%v.css: Fetch CSS Rules failed: %v", mycel.PathPrefix, i, err)
			}
		}

		return doc, nodeMap
	}

	log.Printf("1st pass")
	doc, _ := pass(htm)
	if doc == nil {
		return
	}

	log.Printf("2nd pass")
	log.Printf("Download style...")
	csss := cssSrcs(f, doc)
	doc, nodeMap := pass(htm, csss...)

	// 3rd pass is only needed initially to load the scripts and set the js VM
	// state. During subsequent calls from click handlers that state is kept.
	var scripts []string
	var liveBody *nodes.Node
	if ExperimentalJsInsecure && layouting != ClickRelayout {
		var (
			jsProcessed string
			changed     bool
			err         error
		)

		log.Printf("3rd pass")
		nt := nodes.NewNodeTree(doc, style.Map{}, nodeMap, nil)
		jsSrcs := js.Srcs(nt)
		downloads := make(map[string]string)
		for _, src := range jsSrcs {
			url, err := f.LinkedUrl(src)
			if err != nil {
				log.Printf("error parsing %v", src)
				continue
			}
			log.Printf("Download %v", url)
			buf, _, err := f.Get(url)
			if err != nil {
				log.Printf("error downloading %v", url)
				continue
			}
			downloads[src] = string(buf)
		}
		scripts = js.Scripts(nt, downloads)
		w.b.fs.Update(f.Origin().String(), htm, csss, scripts)
		w.b.fs.SetDOM(nt)
		if w.b.js != nil {
			w.b.js.Stop()
		}
		w.b.js, jsProcessed, changed, err = processJS2(f, nt, scripts...)
		if w.b.js != nil && w.b.js.Root != nil {
			if bodies, qerr := w.b.js.Root.Query("body"); qerr == nil && len(bodies) > 0 {
				liveBody = bodies[0]
			}
		}
		if changed && err == nil {
			htm = jsProcessed
			if debugPrintHtml {
				log.Printf("%v\n", jsProcessed)
			}
			doc, nodeMap = pass(htm, csss...)
		} else if err != nil {
			log.Errorf("JS error: %v", err)
		}
		log.Infof("JS pipeline end")
	}
	if f.Ctx().Err() != nil {
		return
	}
	var countHtmlNodes func(*html.Node) int
	countHtmlNodes = func(n *html.Node) (num int) {
		num++
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			num += countHtmlNodes(c)
		}
		return
	}
	log.Printf("%v html nodes found...", countHtmlNodes(doc))

	body := grep(doc, "body")
	if body == nil {
		// TODO: handle frameset without noframes
		log.Errorf("html has no body")
		return
	}

	log.Printf("Layout website...")
	nt := nodes.NewNodeTree(body, style.Map{}, nodeMap, &nodes.Node{})
	if liveBody != nil {
		// After scripts run, lay out the live DOM directly. Re-parsing a
		// serialized document would drop shadow roots and their event state.
		nt = liveBody
	}
	if scroller != nil {
		scroller.Free()
		scroller = nil
	}

	if !Headless {
		// Check if root is a grid container and use appropriate layout
		var rootUI duit.UI
		if nt.Style().IsGrid() {
			log.Printf("Using GridBox layout for grid container root")
			rootUI = NewGridBox(w.b, nt)
		} else {
			log.Printf("Using FlexBox layout for root")
			rootUI = NewFlexBox(w.b, nt)
		}
		scroller = duitx.NewScroll(dui, rootUI)
		numElements := 0
		TraverseTree(scroller, func(ui duit.UI) {
			numElements++
		})
		w.UI = scroller
		log.Printf("Layouting done (%v elements created)", numElements)
	} else {
		log.Infof("Headless: UI creation skipped")
	}

	// Store CSS sources so live relayout can reuse them without re-fetching.
	w.csss = csss
	w.b.fs.Update(f.Origin().String(), htm, csss, scripts)
	w.b.fs.SetDOM(nt)
}

func cssSrcs(f mycel.Fetcher, doc *html.Node) (srcs []string) {
	srcs = make([]string, 0, 20)
	srcs = append(srcs, style.AddOnCSS)
	ntAll := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	ntAll.Traverse(func(r int, n *nodes.Node) {
		switch n.Data() {
		case "style":
			if t := strings.ToLower(n.Attr("type")); t == "" || t == "text/css" {
				css := n.ContentString(true)
				log.Printf("css: include style tag (%d bytes)", len(css))
				srcs = append(srcs, css)
			} else {
				log.Printf("css: skip style tag type=%v", t)
			}
		case "link":
			relTokens := strings.Fields(strings.ToLower(n.Attr("rel")))
			hasStylesheetRel := false
			hasAlternateRel := false
			for _, tok := range relTokens {
				if tok == "stylesheet" {
					hasStylesheetRel = true
				} else if tok == "alternate" {
					hasAlternateRel = true
				}
			}
			isStylesheet := hasStylesheetRel && !hasAlternateRel
			linkType := strings.ToLower(strings.TrimSpace(n.Attr("type")))
			if linkType != "" && linkType != "text/css" {
				isStylesheet = false
			}
			if m := n.Attr("media"); m != "" {
				matches, errMatch := style.MatchQuery(m, style.MediaValues)
				if errMatch != nil {
					log.Errorf("match query %v: %v", m, errMatch)
				}
				if !matches {
					return
				}
			}
			href := n.Attr("href")
			if isStylesheet {
				url, err := f.LinkedUrl(href)
				if err != nil {
					log.Errorf("css: error parsing %v: %v", href, err)
					return
				}
				log.Printf("css: downloading %v", url)
				buf, contentType, err := f.Get(url)
				if err != nil {
					log.Errorf("css: error downloading %v: %v", url, err)
					return
				}
				if contentType.IsCSS() {
					srcs = append(srcs, string(buf))
				} else if contentType.IsEmpty() && (strings.HasSuffix(strings.ToLower(url.Path), ".css") || strings.HasPrefix(strings.TrimSpace(string(buf)), "/*")) {
					// Tolerate broken servers that omit Content-Type for stylesheet URLs.
					srcs = append(srcs, string(buf))
				} else {
					log.Printf("css: unexpected content type %v for %v", contentType.MediaType, url)
				}
			} else {
				log.Printf("css: skipped link rel=%v href=%v", n.Attr("rel"), href)
			}
		}
	})
	return
}

func formData(n, submitBtn *html.Node) (data url.Values) {
	data = make(url.Values)
	nm := attr(*n, "name")

	switch n.Data {
	case "input", "select":
		if attr(*n, "type") == "submit" && n != submitBtn {
			return
		}
		if nm != "" {
			data.Set(nm, attr(*n, "value"))
		}
	case "textarea":
		nn := nodes.NewNodeTree(n, style.Map{}, make(map[*html.Node]style.Map), nil)

		if nm != "" {
			data.Set(nm, nn.ContentString(false))
		}
	}

	for c := n.FirstChild; c != nil; c = c.NextSibling {
		for k, vs := range formData(c, submitBtn) {
			for _, v := range vs {
				data.Add(k, v)
			}
		}
	}

	return
}

func escapeValues(ct mycel.ContentType, q url.Values) (qe url.Values) {
	qe = make(url.Values)
	enc := encoding.HTMLEscapeUnsupported(ct.Encoding().NewEncoder())

	for k, vs := range q {
		ke, err := enc.String(k)
		if err != nil {
			log.Errorf("string: %v", err)
			ke = k
		}
		for _, v := range vs {
			ve, err := enc.String(v)
			if err != nil {
				log.Errorf("string: %v", err)
				ve = v
			}
			qe.Add(ke, ve)
		}
	}

	return
}

func (b *Browser) submit(form *nodes.Node, submitBtn *nodes.Node) {
	var err error
	var buf []byte
	var contentType mycel.ContentType

	if form == nil {
		return
	}

	method := "GET" // TODO
	if m := form.Attr("method"); m != "" {
		method = strings.ToUpper(m)
	}
	uri := b.URL()
	if action := form.Attr("action"); action != "" {
		uri, err = b.LinkedUrl(action)
		if err != nil {
			log.Printf("error parsing %v", action)
			return
		}
	}

	var submitBtnHtml *html.Node
	if submitBtn != nil {
		submitBtnHtml = submitBtn.DomSubtree
	}

	if method == "GET" {
		q := uri.Query()
		for k, vs := range formData(form.DomSubtree, submitBtnHtml) {
			q.Set(k, vs[0]) // TODO: what is with the rest?
		}
		uri.RawQuery = escapeValues(b.Website.ContentType, q).Encode()
		buf, contentType, err = b.get(uri, true)
	} else {
		buf, contentType, err = b.PostForm(uri, formData(form.DomSubtree, submitBtnHtml))
	}

	if err != nil {
		log.Errorf("submit form: %v", err)
		return
	}

	if !contentType.IsHTML() {
		log.Errorf("post: unexpected %v", contentType)
		return
	}

	b.render(contentType, buf)
}
