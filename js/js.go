package js

import (
	"fmt"
	"sync"
	"time"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel"
	log "github.com/psilva261/mycel/logger"
	"github.com/psilva261/mycel/nodes"
)

var timeout = 60 * time.Second

var (
	instances sync.Map
)

type JS struct {
	Runtime   *goja.Runtime
	Root      *nodes.Node
	Document  *goja.Object
	nodeCache map[*nodes.Node]*goja.Object
	listeners map[*goja.Object]map[string][]EventListener
	protos    map[string]*goja.Object

	jobQueue chan func()
	timers   map[int]*time.Timer
	timerID  int
	mu       sync.Mutex

	Fetcher mycel.Fetcher
}

func (js *JS) call(fn, cmd string, args ...string) (resp string, err error) {
	if cmd == "click" && len(args) > 0 {
		resp, _, err = js.TriggerClick(args[0])
		return
	}
	return "", fmt.Errorf("command %s not implemented in goja mode", cmd)
}

// Start with pre-defined scripts
func Start(f mycel.Fetcher, nt *nodes.Node, scripts ...string) (js *JS, resHtm string, changed bool, err error) {
	js = &JS{
		Runtime:   goja.New(),
		Root:      nt,
		nodeCache: make(map[*nodes.Node]*goja.Object),
		listeners: make(map[*goja.Object]map[string][]EventListener),
		protos:    make(map[string]*goja.Object),
		jobQueue:  make(chan func(), 1024),
		timers:    make(map[int]*time.Timer),
		Fetcher:   f,
	}

	js.initPrototypes()
	js.setupBridge()

	log.Infof("Start Goja JS Engine")
	instances.Store(js, true)

	for _, s := range scripts {
		es5, terr := transpile(s)
		if terr != nil {
			log.Errorf("transpile error: %v", terr)
			es5 = s // try fallback
		}
		_, err = js.Runtime.RunString(es5)
		if err != nil {
			log.Errorf("js execution error: %v", err)
			err = nil // Continue with next script
		} else {
			changed = true
		}
	}

	if nt != nil {
		resHtm, _ = nt.Serialized()
	}

	return
}

func StopAll() {
	instances.Range(func(k, _ any) bool {
		js := k.(*JS)
		js.Stop()
		instances.Delete(js)
		return true
	})
}

func (js *JS) Stop() {
	log.Infof("Stop Goja Engine")
	js.mu.Lock()
	defer js.mu.Unlock()
	for _, t := range js.timers {
		t.Stop()
	}
	instances.Delete(js)
}

func (js *JS) RunEventLoop() {
	for {
		select {
		case job := <-js.jobQueue:
			job()
		default:
			js.mu.Lock()
			hasTimers := len(js.timers) > 0
			js.mu.Unlock()
			if !hasTimers {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
}

// TriggerClick, and return the result html
func (js *JS) TriggerClick(selector string) (newHTML string, ok bool, err error) {
	if js.Root == nil {
		return "", false, fmt.Errorf("no root")
	}
	ns, err := js.Root.Query(selector)
	if err != nil || len(ns) == 0 {
		return "", false, err
	}

	// Simply mark as changed for now. In a real DOM we'd trigger events.
	newHTML, err = js.Root.Serialized()
	ok = err == nil
	return
}
