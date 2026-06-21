package main

import (
	"fmt"
	"image"
	"net/url"
	"os"
	"os/signal"
	"runtime"
	"runtime/pprof"
	"strconv"
	"strings"
	"syscall"
	"time"

	"9fans.net/go/draw"
	"github.com/mjl-/duit"
	"github.com/psilva261/mycel/browser"
	"github.com/psilva261/mycel/browser/duitx"
	"github.com/psilva261/mycel/js"
	log "github.com/psilva261/mycel/logger"
	"github.com/psilva261/mycel/style"
)

var (
	dui         *duit.DUI
	b           *browser.Browser
	cpuprofile  string
	memprofile  string
	loc         string = "http://9p.io"
	dbg         bool
	v           View
	Style       = style.Map{}
	controlPort int
)

func init() {
	browser.EnableNoScriptTag = true
}

type View interface {
	Render() []*duit.Kid
}

type Nav struct {
	LocationField *duit.Field
	StatusBar     *duit.Label
}

func NewNav() (n *Nav) {
	n = &Nav{
		StatusBar: &duit.Label{
			Text: "",
		},
	}
	n.LocationField = &duit.Field{
		Text: loc,
		Font: Style.Font(),
		Keys: n.keys,
	}
	return
}

func (n *Nav) keys(k rune, m draw.Mouse) (e duit.Event) {
	if k == browser.EnterKey && !b.Loading() {
		a := n.LocationField.Text
		// Only prepend http:// if there's no scheme at all
		if !strings.Contains(a, "://") {
			a = "http://" + a
		}
		u, err := url.Parse(a)
		if err != nil {
			log.Errorf("parse url: %v", err)
			return
		}
		return b.LoadUrl(u, true)
	}
	return
}

func (n *Nav) Render() []*duit.Kid {
	uis := []duit.UI{
		&duit.Grid{
			Columns: 3,
			Halign:  []duit.Halign{duit.HalignLeft, duit.HalignLeft, duit.HalignRight},
			Valign:  []duit.Valign{duit.ValignMiddle, duit.ValignMiddle, duit.ValignMiddle},
			Kids: duit.NewKids(
				&duit.Button{
					Text:  "Back",
					Font:  browser.Style.Font(),
					Click: b.Back,
				},
				&duit.Button{
					Text: "Stop",
					Font: browser.Style.Font(),
					Click: func() duit.Event {
						b.Cancel()
						return duit.Event{
							Consumed: true,
						}
					},
				},
				&duit.Box{
					Kids: duit.NewKids(
						n.LocationField,
					),
				},
			),
		},
		n.StatusBar,
	}
	if b != nil {
		uis = append(uis, b.Website)
	}
	return duit.NewKids(uis...)
}

type Confirm struct {
	text  string
	value string
	res   chan *string
	done  bool
}

func (c *Confirm) Render() []*duit.Kid {
	f := &duit.Field{
		Text: c.value,
	}
	return duit.NewKids(
		&duit.Grid{
			Columns: 3,
			Padding: duit.NSpace(3, duit.SpaceXY(5, 3)),
			Halign:  []duit.Halign{duit.HalignLeft, duit.HalignLeft, duit.HalignRight},
			Valign:  []duit.Valign{duit.ValignMiddle, duit.ValignMiddle, duit.ValignMiddle},
			Kids: duit.NewKids(
				&duit.Button{
					Text: "Ok",
					Font: browser.Style.Font(),
					Click: func() (e duit.Event) {
						if c.done {
							return
						}
						s := f.Text
						c.res <- &s
						c.done = true
						e.Consumed = true
						v = NewNav()
						render()
						return
					},
				},
				&duit.Button{
					Text: "Abort",
					Font: browser.Style.Font(),
					Click: func() (e duit.Event) {
						if c.done {
							return
						}
						close(c.res)
						c.done = true
						e.Consumed = true
						v = NewNav()
						render()
						return
					},
				},
				f,
			),
		},
		&duit.Label{
			Text: c.text,
		},
	)
}

func render() {
	white, err := dui.Display.AllocImage(image.Rect(0, 0, 1, 1), draw.ARGB32, true, 0xffffffff)
	if err != nil {
		log.Errorf("%v", err)
	}
	dui.Top.UI = &duitx.Box{
		Kids:       v.Render(),
		Background: white,
		Height:     -1,
		Disp:       duitx.Flex,
		Dir:        duitx.Column,
	}
	if b != nil {
		browser.PrintTree(b.Website.UI)
	}
	log.Printf("Render.....")
	// Clear the screen before rendering to avoid ghost content from the previous page.
	if dui.Display != nil && dui.Display.Image != nil {
		dui.Display.Image.Draw(dui.Display.Image.Bounds(), dui.Display.White, nil, image.ZP)
	}
	dui.MarkLayout(dui.Top.UI)
	dui.MarkDraw(dui.Top.UI)
	dui.Render()
	log.Printf("Rendering done")
}

func Main() (err error) {
	log.Infof("Main started")

	if !browser.Headless {
		dui, err = duit.NewDUI("mycel", nil) // TODO: rm global var
		if err != nil {
			return fmt.Errorf("new dui: %w", err)
		}
		log.Infof("duit.NewDUI success")
		dui.Debug = dbg
		resize()
		log.Infof("resize success")

		style.Init(dui)
		log.Infof("style.Init success")
		v = NewNav()
		render()
		log.Infof("initial render success")
	} else {
		style.Init(nil)
		log.Infof("style.Init(nil) success")
	}

	b = &browser.Browser{
		LocCh: make(chan string, 10),
	}
	b = browser.NewBrowser(dui, loc)
	log.Infof("NewBrowser success, url=%s", loc)
	if controlPort > 0 {
		b.StartControlServer(controlPort)
		log.Infof("Control server started on %d", controlPort)
	}

	if !browser.Headless {
		b.Download = func(res chan *string) {
			v = &Confirm{
				text:  fmt.Sprintf("Download %v", b.URL()),
				value: "/download.file",
				res:   res,
			}
			render()
		}
		v = NewNav()
		render()
	} else {
		b.Download = func(res chan *string) {
			log.Infof("Download requested (headless): %v", b.URL())
			close(res)
		}
	}

	if browser.Headless {
		log.Infof("Entering headless event loop")
		for {
			select {
			case loc = <-b.LocCh:
				log.Infof("Headless loc=%v", loc)
				ue, err := url.QueryUnescape(loc)
				if err == nil {
					loc = ue
				}
			case msg := <-b.StatusCh:
				if msg != "" {
					// log.Infof("Status: %s", msg)
				}
			}
		}
	}

	for {
		select {
		case e := <-dui.Inputs:
			//log.Infof("e=%v", e)
			dui.Input(e)
			if e.Type == duit.InputResize {
				resize()
			}

		case loc = <-b.LocCh:
			log.Infof("loc=%v", loc)
			ue, err := url.QueryUnescape(loc)
			if err == nil {
				loc = ue
			} else {
				log.Errorf("unescape %v: %v", loc, err)
			}
			if nav, ok := v.(*Nav); ok {
				nav.LocationField.Text = loc
				dui.MarkLayout(nav.LocationField)
				dui.MarkDraw(nav.LocationField)
				dui.Render()
			}

		case msg := <-b.StatusCh:
			if nav, ok := v.(*Nav); ok {
				if msg == "" {
					// Page finished loading — wire new Website.UI into the display tree.
					nav.StatusBar.Text = ""
					render()
				} else {
					nav.StatusBar.Text += msg + "\n"
					dui.MarkLayout(nav.StatusBar)
					dui.MarkDraw(nav.StatusBar)
					dui.Render()
				}
			}

		case <-b.DrawCh:
			// JS triggered a DOM change — rebuild the UI tree from the current
			// live DOM state (Ladybird-style deferred rendering step).
			log.Printf("Live layout update triggered by JavaScript")
			b.Website.Relayout()
			render()

		case err, ok := <-dui.Error:
			//log.Infof("err=%v", err)
			if !ok {
				finalize()
				return nil
			}
			log.Printf("main: duit: %s\n", err)
		}
	}
}

func usage() {
	fmt.Printf("usage: mycel [-v|-vv] [-h] [-jsinsecure] [-control-port port] [-cpu|-mem fn] [startPage]\n")
	os.Exit(1)
}

func main() {
	quiet := true
	args := os.Args[1:]
	for len(args) > 0 {
		switch args[0] {
		case "-vv":
			quiet = false
			dbg = true
			args = args[1:]
		case "-v":
			quiet = false
			args = args[1:]
		case "-h":
			usage()
			args = args[1:]
		case "-jsinsecure":
			browser.ExperimentalJsInsecure = true
			args = args[1:]
		case "-control-port":
			if len(args) < 2 {
				usage()
			}
			p, err := strconv.Atoi(args[1])
			if err != nil {
				log.Fatalf("invalid port: %v", err)
			}
			controlPort = p
			args = args[2:]
		case "-cpu":
			cpuprofile, args = args[1], args[2:]
		case "-mem":
			memprofile, args = args[1], args[2:]
		case "-headless":
			browser.Headless = true
			args = args[1:]
		default:
			if len(args) > 1 {
				usage()
			}
			loc, args = args[0], args[1:]
		}
	}

	if quiet {
		log.SetQuiet()
	} else {
		// Direct write test
		if f, err := os.OpenFile("/tmp/mycel_init.log", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644); err == nil {
			fmt.Fprintf(f, "INIT: quiet=%v, dbg=%v, args=%v\n", quiet, dbg, os.Args)
			f.Sync()
			f.Close()
		}
		// Tee log output to a file since devdraw may capture stderr
		if err := log.SetLogFile("/tmp/mycel.log"); err != nil {
			fmt.Fprintf(os.Stderr, "Warning: could not set log file: %v\n", err)
		}
	}

	if cpuprofile != "" {
		f, err := os.Create(cpuprofile)
		if err != nil {
			log.Fatalf("%v", err)
		}
		pprof.StartCPUProfile(f)
		go func() {
			<-time.After(time.Minute)
			pprof.StopCPUProfile()
			f.Close()
			os.Exit(2)
		}()
	}

	if memprofile != "" {
		f, err := os.Create(memprofile)
		if err != nil {
			log.Fatalf("%v", err)
		}
		go func() {
			<-time.After(time.Minute)
			runtime.GC()
			pprof.WriteHeapProfile(f)
			f.Close()
			os.Exit(2)
		}()
	}

	log.Debug = dbg

	done := make(chan os.Signal, 1)
	signal.Notify(done, os.Interrupt, syscall.SIGTERM)

	go func() {
		<-done
		finalize()
	}()

	if err := Main(); err != nil {
		log.Fatalf("Main: %v", err)
	}
}

func finalize() {
	js.StopAll()
	os.Exit(1)
}

func resize() {
	size := dui.Display.ScreenImage.R.Size()
	style.WindowWidth = size.X / dui.Scale(1)
	style.WindowHeight = size.Y / dui.Scale(1)
}
