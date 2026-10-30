package js

import (
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel"
	log "github.com/psilva261/mycel/logger"
	"github.com/psilva261/mycel/nodes"
)

var timeout = 60 * time.Second

var (
	instances  sync.Map
	LayoutHook func(root *nodes.Node)
)

type insertionStep struct {
	node *nodes.Node
	kind byte // 's' script, 'f' frame, 'm' meta
}

type attrIdentity struct {
	node *nodes.Node
	ns   string
	key  string
}

type observation struct {
	target                *nodes.Node
	childList             bool
	subtree               bool
	attributes            bool
	characterData         bool
	attributeOldValue     bool
	attributeFilter       []string
	characterDataOldValue bool
}

type JS struct {
	Runtime      *goja.Runtime
	Root         *nodes.Node
	Document     *goja.Object
	nodeCache    map[*nodes.Node]*goja.Object
	documentURLs map[*nodes.Node]*url.URL
	listeners    map[*goja.Object]map[string][]EventListener
	protos       map[string]*goja.Object

	jobQueue chan func()
	timers   map[int]*time.Timer
	timerID  int
	mu       sync.Mutex

	stopped                   bool
	Fetcher                   mycel.Fetcher
	selection                 *goja.Object
	activeRanges              []*goja.Object
	activeIterators           []*goja.Object
	reportingError            bool
	firstPaintTime            float64
	elementRendered           func(*nodes.Node) bool
	parseVisibilityActive     bool
	parseVisibilityBoundary   *nodes.Node
	parseVisibilityExtra      *nodes.Node
	currentScriptNode         *nodes.Node
	lastParserScriptNode      *nodes.Node
	renderBlockingTest        bool
	layoutDirty               bool
	layoutMu                  sync.Mutex
	partialUpdatesTest        bool
	designModes               map[*nodes.Node]string
	topLayer                  map[*nodes.Node]bool
	popoverOpen               map[*nodes.Node]bool
	popoverClosing            map[*nodes.Node]bool
	overlayDelayed            map[*nodes.Node]bool
	overrideMu                sync.Mutex
	overrideWindow            *goja.Object
	overrideDocument          *goja.Object
	delayDynamicResources     bool
	scheduledScriptLoads      map[*nodes.Node]bool
	executingScheduledScripts map[*nodes.Node]bool
	pendingRenderBlockers     int
	renderBlockerNodes        map[*nodes.Node]bool
	cancelledResourceLoads    map[*nodes.Node]bool
	elementStreams            map[*nodes.Node]*elementStreamState
	initialBlockTargets       map[*nodes.Node]string
	initialBlockTargetNodes   map[*nodes.Node]*nodes.Node
	OnSubmit                  func(form, submitter *nodes.Node)
	Width                     int
	Height                    int
	ReadyState                string // "loading", "interactive", "complete"
	Referrer                  string
	activeElement             *goja.Object
	focusedNode               *nodes.Node
	customDefs                map[string]goja.Value
	customValidity            map[*nodes.Node]string
	inputValues               map[*nodes.Node]string
	checkedValues             map[*nodes.Node]bool
	indeterminateValues       map[*nodes.Node]bool
	modalDialogs              map[*nodes.Node]bool
	activeElements            map[*nodes.Node]bool
	activeObservers           []*goja.Object
	mutationQueues            map[*goja.Object][]*goja.Object
	observerTargets           map[*goja.Object][]observation
	mutationMicrotaskQueued   bool
	mutationObserversSuppress int
	localStorage              map[string]string
	sessionStorage            map[string]string
	executedScripts           map[*nodes.Node]bool
	deferredScripts           []func()
	eventLoopActive           bool
	microtasks                []func()
	scriptSuppress            int
	initialNodes              map[*nodes.Node]bool
	shadowRoots               []*nodes.Node
	linkEventState            map[*nodes.Node]string
	pendingAttrOld            map[*nodes.Node]map[string]string
	pendingAttrNS             map[*nodes.Node]map[string]string
	preferredStyleTitle       map[*nodes.Node]string
	adoptedSheetNodes         map[*nodes.Node]bool
	inlinePropertyBaseURL     map[*nodes.Node]map[string]string
	adoptedSheetArrays        map[*nodes.Node]*goja.Object
	loadedStyleLinks          map[*nodes.Node]bool
	nonceValues               map[*nodes.Node]string
	attrWrappers              map[attrIdentity]*goja.Object
	pointerCapture            map[int64]*nodes.Node
	optionSelected            map[*nodes.Node]bool
	slotSignatures            map[*nodes.Node]string
	atomicMove                int
	referrerPolicy            string
	scriptBatchDepth          int
	pendingInsertionSteps     []insertionStep
	pendingInsertionSeen      map[*nodes.Node]bool
	pendingFrameNodes         map[*nodes.Node]bool
	constructingNode          *nodes.Node
	rafCallbacks              []goja.Callable
	rafPumpScheduled          bool
	fullscreenElement         *nodes.Node
	collectionCache           map[string]goja.Value
	ariaSingle                map[*nodes.Node]map[string]*nodes.Node
	ariaLists                 map[*nodes.Node]map[string][]*nodes.Node
	ariaListCache             map[*nodes.Node]map[string]goja.Value
	cookieValue               string
	loadTime                  time.Time
	lastModifiedValue         string
	scriptStack               []*nodes.Node
	animations                []*animation
	transitions               map[*nodes.Node]map[string]*transition
	keyframesCache            map[string][]animKeyframe
	stylesDirty               bool

	// Tracks nullable IDL attributes that have been explicitly set to null
	// Key: *nodes.Node pointer cast to uintptr, Value: map[attrName]isNull
	nullableNullAttrs map[uintptr]map[string]bool

	// Proxy wrapper for DOMTokenList to support indexed access
	domTokenListProxyWrapper func(*goja.Object) goja.Value

	OpenedWindows []*goja.Object

	// Worker factory for creating workers
	WorkerFactory interface {
		Create(scriptPath string) int
		Destroy(id int)
		PostMessageToWorker(id int, data interface{}) error
		WorkerPostMessage(fromID, toID int, data interface{}) error
		SetMessageCallback(id int, cb func(interface{}))
	}

	// Live layout: non-blocking signal channel for DOM mutations
	// that should trigger a re-layout of the duit tree.
	RelayoutChan chan struct{}

	historyStack []historyEntry
	historyIndex int
}

type historyEntry struct {
	state goja.Value
	title string
	url   *url.URL
}

func (js *JS) CompleteLoading() {
	js.mu.Lock()
	if js.ReadyState != "loading" {
		js.mu.Unlock()
		return
	}
	js.ReadyState = "interactive"
	deferred := append([]func(){}, js.deferredScripts...)
	js.deferredScripts = js.deferredScripts[:0]
	js.mu.Unlock()

	for _, run := range deferred {
		js.enqueueOrRun(run, true)
	}

	// Trigger DOMContentLoaded
	js.QueueJob(func() {
		js.TriggerEvent(js.Document, "DOMContentLoaded")
		js.TriggerEvent(js.Runtime.GlobalObject(), "DOMContentLoaded")
	})

	// Soon after, complete
	go func() {
		time.Sleep(100 * time.Millisecond) // Give it some time
		for js.hasPendingRenderBlockers() {
			time.Sleep(5 * time.Millisecond)
		}
		js.mu.Lock()
		js.ReadyState = "complete"
		js.mu.Unlock()
		js.QueueJob(func() {
			js.mu.Lock()
			js.firstPaintTime = float64(time.Now().UnixNano()) / 1e6
			js.mu.Unlock()
			js.TriggerEvent(js.Document, "load")
			js.TriggerEvent(js.Runtime.GlobalObject(), "load")
		})
	}()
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
	if nt != nil && nt.Type() == html.DocumentNode {
		nt.SetOwner(nt)
	}
	var originURL *url.URL
	if f != nil {
		originURL = f.Origin()
	}
	if originURL == nil {
		originURL, _ = url.Parse("http://localhost/")
	}

	js = &JS{
		Runtime:           goja.New(),
		Root:              nt,
		nodeCache:         make(map[*nodes.Node]*goja.Object),
		documentURLs:      make(map[*nodes.Node]*url.URL),
		listeners:         make(map[*goja.Object]map[string][]EventListener),
		protos:            make(map[string]*goja.Object),
		jobQueue:          make(chan func(), 1024),
		timers:            make(map[int]*time.Timer),
		Fetcher:           f,
		ReadyState:        "loading",
		layoutDirty:       true,
		localStorage:      make(map[string]string),
		sessionStorage:    make(map[string]string),
		executedScripts:   make(map[*nodes.Node]bool),
		deferredScripts:   make([]func(), 0, 8),
		microtasks:        make([]func(), 0, 8),
		scriptSuppress:    0,
		initialNodes:      make(map[*nodes.Node]bool),
		shadowRoots:       make([]*nodes.Node, 0, 8),
		customDefs:        make(map[string]goja.Value),
		linkEventState:    make(map[*nodes.Node]string),
		nullableNullAttrs: make(map[uintptr]map[string]bool),
		RelayoutChan:      make(chan struct{}, 1),
		mutationQueues:    make(map[*goja.Object][]*goja.Object),
		observerTargets:   make(map[*goja.Object][]observation),
		historyStack: []historyEntry{
			{state: goja.Null(), title: "", url: originURL},
		},
		historyIndex: 0,
	}

	js.initPrototypes()
	js.setupBridge()
	if js.WorkerFactory == nil {
		js.WorkerFactory = NewInProcessWorkerFactory(js)
	}

	if nt != nil {
		js.markInitialNodeTree(nt)
		if doc := nt.OwnerDocument(); doc != nil {
			doc.Listener = js
		} else if nt.Type() == 9 { // html.DocumentNode = 9
			nt.Listener = js
		}
		srs := js.applyDeclarativeShadowRoots(js.Root)
		js.applyPartialUpdates(js.Root)
		for _, sr := range srs {
			js.applyPartialUpdates(sr)
		}
		js.refreshDocumentStyles()
	}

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
		js.flushMicrotasks()
	}

	if nt != nil {
		resHtm, _ = nt.Serialized()
	}

	return
}

func (js *JS) markInitialNodeTree(n *nodes.Node) {
	if n == nil {
		return
	}
	js.initialNodes[n] = true
	for _, c := range n.Children {
		js.markInitialNodeTree(c)
	}
}

func (js *JS) isInitialNode(n *nodes.Node) bool {
	if n == nil {
		return false
	}
	return js.initialNodes[n]
}

func (js *JS) registerShadowRoot(sr *nodes.Node) {
	if sr == nil {
		return
	}
	js.mu.Lock()
	defer js.mu.Unlock()
	js.shadowRoots = append(js.shadowRoots, sr)
}

func (js *JS) shadowRootsSnapshot() []*nodes.Node {
	js.mu.Lock()
	defer js.mu.Unlock()
	res := make([]*nodes.Node, 0, len(js.shadowRoots))
	for _, sr := range js.shadowRoots {
		if sr != nil {
			res = append(res, sr)
		}
	}
	return res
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
	if js.stopped {
		js.mu.Unlock()
		return
	}
	js.stopped = true
	for _, t := range js.timers {
		t.Stop()
	}
	js.eventLoopActive = false
	close(js.jobQueue)
	js.mu.Unlock()
	instances.Delete(js)
}

func (js *JS) QueueJob(f func()) {
	js.mu.Lock()
	defer js.mu.Unlock()
	if js.stopped {
		return
	}
	js.jobQueue <- f
}

// markDirty sends a non-blocking signal that the DOM has mutated
// and the duit UI tree should be re-laid-out. The consumer
// (browser.go) debounces this to avoid layout storms.
func (js *JS) markLayoutDirty() {
	js.layoutMu.Lock()
	js.layoutDirty = true
	js.layoutMu.Unlock()
}

func (js *JS) markDirty() {
	js.markLayoutDirty()
	js.stylesDirty = true
	select {
	case js.RelayoutChan <- struct{}{}:
	default:
	}
}

func (js *JS) enqueueOrRun(job func(), preferAsync bool) {
	js.mu.Lock()
	active := js.eventLoopActive
	js.mu.Unlock()
	if preferAsync && active {
		js.QueueJob(job)
		return
	}
	job()
	js.flushMicrotasks()
}

func (js *JS) QueueMicrotask(f func()) {
	js.mu.Lock()
	defer js.mu.Unlock()
	if js.stopped {
		return
	}
	js.microtasks = append(js.microtasks, f)
}

func (js *JS) flushMicrotasks() {
	for {
		js.mu.Lock()
		if js.stopped || len(js.microtasks) == 0 {
			js.mu.Unlock()
			return
		}
		tasks := append([]func(){}, js.microtasks...)
		js.microtasks = js.microtasks[:0]
		js.mu.Unlock()

		for _, task := range tasks {
			task()
		}
	}
}

func (js *JS) DrainMicrotasks() {
	js.flushMicrotasks()
}

func (js *JS) withScriptExecutionSuppressed(fn func()) {
	js.mu.Lock()
	js.scriptSuppress++
	js.mu.Unlock()
	defer func() {
		js.mu.Lock()
		if js.scriptSuppress > 0 {
			js.scriptSuppress--
		}
		js.mu.Unlock()
	}()
	fn()
}

func (js *JS) isScriptExecutionSuppressed() bool {
	js.mu.Lock()
	defer js.mu.Unlock()
	return js.scriptSuppress > 0
}

func (js *JS) RunEventLoop() {
	js.mu.Lock()
	js.eventLoopActive = true
	js.mu.Unlock()
	defer func() {
		js.mu.Lock()
		js.eventLoopActive = false
		js.mu.Unlock()
	}()

	for job := range js.jobQueue {
		if js.stopped {
			return
		}
		job()
		js.flushMicrotasks()
	}
}

// TriggerClick fires a click event on the element matching selector.
// Returns ok=true only if a JS event listener was registered for the click,
// meaning JS consumed it. If no listener exists, ok=false lets the native
// link handler (makeLink) navigate instead.
func (js *JS) TriggerClick(selector string) (newHTML string, ok bool, err error) {
	if js.Root == nil {
		return "", false, fmt.Errorf("no root")
	}
	ns, err := js.Root.Query(selector)
	if err != nil || len(ns) == 0 {
		return "", false, err
	}
	n := ns[0]

	// Check if this element or any ancestor has a JS click listener registered.
	nodeObj := js.wrapNode(n)
	if nodeObj == nil {
		return "", false, nil
	}
	obj := nodeObj.ToObject(js.Runtime)

	hasClickListener := false
	if obj != nil {
		if listeners, exists := js.listeners[obj]; exists {
			if _, hasClick := listeners["click"]; hasClick {
				hasClickListener = len(listeners["click"]) > 0
			}
		}
	}

	// Also check for inline onclick attribute.
	if !hasClickListener && n.Attr("onclick") != "" {
		hasClickListener = true
	}

	if !hasClickListener {
		// No JS handler — let native makeLink handle it.
		return "", false, nil
	}

	// Fire the click event through the JS engine.
	js.QueueJob(func() {
		call := goja.FunctionCall{
			This: nodeObj,
			Arguments: []goja.Value{
				js.Runtime.ToValue(map[string]interface{}{
					"type":    "click",
					"bubbles": true,
				}),
			},
		}
		js.dispatchEventJS(call)
	})

	newHTML, err = js.Root.Serialized()
	ok = err == nil
	return
}
func (js *JS) OnMutation(parent, child *nodes.Node, offset int, removal bool) {
	js.mu.Lock()
	ranges := make([]*goja.Object, len(js.activeRanges))
	copy(ranges, js.activeRanges)
	iterators := make([]*goja.Object, len(js.activeIterators))
	copy(iterators, js.activeIterators)
	observers := make([]*goja.Object, len(js.activeObservers))
	copy(observers, js.activeObservers)
	js.mu.Unlock()

	for _, r := range ranges {
		js.adjustRange(r, parent, child, offset, removal)
	}
	if removal {
		for _, it := range iterators {
			js.adjustNodeIterator(it, parent, child, offset)
		}
	}

	if !js.isMutationObserversSuppressed() {
		for _, obs := range observers {
			if js.isObserving(obs, parent, "childList") {
				js.queueMutation(obs, parent, child, offset, removal)
			}
		}
	}

	// Element-reference getters cache their FrozenArray result; any tree
	// mutation can change the visible (in-scope) members.
	js.ariaListCache = nil

	atomic := js.inAtomicMove()
	if removal {
		if !atomic {
			js.cancelResourceLoads(child)
		}
		js.updateSelectAfterRemoval(parent, child, offset)
	} else {
		parentIsScript := parent != nil && parent.Type() == html.ElementNode && strings.EqualFold(parent.Data(), "script")
		if parentIsScript {
			if js.scriptBatchDepth > 0 {
				js.queueInsertionStep(parent, 's')
				js.markPendingFrames(parent)
			} else {
				// Child changes inside a connected script trigger its
				// preparation (and execution) synchronously.
				js.maybeExecuteScript(parent)
			}
		}
		if !atomic {
			js.fixRadioGroups(child)
			if js.scriptBatchDepth > 0 {
				js.queueInsertionSteps(child)
			} else if !parentIsScript {
				js.maybeExecuteInsertedNode(child)
			}
			clearNonceAttributes(child)
			js.releasePointerCaptureIn(child)
		}
		js.updateSelectAfterInsertion(parent, child)
	}
	js.refreshSlotSignatures(child)
	js.maybeRefreshStylesForMutation(child)
	js.maybeRefreshStylesForMutation(parent)
	js.markLayoutDirty()
}

func (js *JS) OnCharacterDataModified(node *nodes.Node, oldValue string) {
	js.mu.Lock()
	observers := make([]*goja.Object, len(js.activeObservers))
	copy(observers, js.activeObservers)
	js.mu.Unlock()

	if !js.isMutationObserversSuppressed() {
		for _, obs := range observers {
			if js.isObserving(obs, node, "characterData") {
				js.queueCharacterDataMutation(obs, node, oldValue)
			}
		}
	}
	js.markLayoutDirty()
}

func (js *JS) isMutationObserversSuppressed() bool {
	js.mu.Lock()
	defer js.mu.Unlock()
	return js.mutationObserversSuppress > 0
}

func (js *JS) suppressMutationObservers() {
	js.mu.Lock()
	js.mutationObserversSuppress++
	js.mu.Unlock()
}

func (js *JS) unsuppressMutationObservers() {
	js.mu.Lock()
	if js.mutationObserversSuppress > 0 {
		js.mutationObserversSuppress--
	}
	js.mu.Unlock()
}

// observesAttribute applies an observation's attributeFilter to attr.
func (js *JS) observesAttribute(obs *goja.Object, attr string) bool {
	js.mu.Lock()
	targets := js.observerTargets[obs]
	js.mu.Unlock()
	for _, o := range targets {
		if len(o.attributeFilter) == 0 {
			return true
		}
		attr = localNameForKey(attr)
		for _, f := range o.attributeFilter {
			if strings.EqualFold(f, attr) {
				return true
			}
		}
	}
	return false
}

// attributeNamespaceForKey resolves the namespace of an attribute by name.
func (js *JS) attributeNamespaceForKey(n *nodes.Node, attr string) string {
	if n == nil || n.DomSubtree == nil {
		return ""
	}
	for _, a := range n.DomSubtree.Attr {
		if a.Key == attr {
			return a.Namespace
		}
	}
	js.mu.Lock()
	if m := js.pendingAttrNS[n]; m != nil {
		local := localNameForKey(attr)
		if ns, ok := m[local]; ok {
			delete(m, local)
			if len(m) == 0 {
				delete(js.pendingAttrNS, n)
			}
			js.mu.Unlock()
			return ns
		}
	}
	js.mu.Unlock()
	return ""
}

// setPendingAttributeNS remembers the namespace of an attribute that is about
// to be removed.
func (js *JS) setPendingAttributeNS(n *nodes.Node, local, ns string) {
	if n == nil || ns == "" {
		return
	}
	js.mu.Lock()
	if js.pendingAttrNS == nil {
		js.pendingAttrNS = make(map[*nodes.Node]map[string]string)
	}
	m := js.pendingAttrNS[n]
	if m == nil {
		m = make(map[string]string)
		js.pendingAttrNS[n] = m
	}
	m[local] = ns
	js.mu.Unlock()
}

func (js *JS) isObserving(obs *goja.Object, node *nodes.Node, mType string) bool {
	js.mu.Lock()
	targets, ok := js.observerTargets[obs]
	js.mu.Unlock()
	if !ok {
		return false
	}

	for _, o := range targets {
		match := false
		if o.subtree {
			match = js.isDescendantOrSelf(node, o.target)
		} else {
			match = (node == o.target)
		}

		if match {
			switch mType {
			case "childList":
				if o.childList {
					return true
				}
			case "attributes":
				if o.attributes {
					return true
				}
			case "characterData":
				if o.characterData {
					return true
				}
			}
		}
	}
	return false
}

// newMutationRecord creates a MutationRecord instance.
func (js *JS) newMutationRecord() *goja.Object {
	record := js.Runtime.NewObject()
	if proto := js.protos["MutationRecord"]; proto != nil {
		record.SetPrototype(proto)
	}
	return record
}

// queueChildListRecord queues one childList MutationRecord describing a batch
// of added and/or removed nodes.
func (js *JS) queueChildListRecord(parent *nodes.Node, added, removed []*nodes.Node, prev, next *nodes.Node) {
	if parent == nil || (len(added) == 0 && len(removed) == 0) || js.isMutationObserversSuppressed() {
		return
	}
	js.mu.Lock()
	observers := make([]*goja.Object, len(js.activeObservers))
	copy(observers, js.activeObservers)
	js.mu.Unlock()
	for _, obs := range observers {
		if !js.isObserving(obs, parent, "childList") {
			continue
		}
		record := js.newMutationRecord()
		record.Set("type", "childList")
		record.Set("target", js.wrapNode(parent))
		record.Set("addedNodes", js.wrapNodeList(added))
		record.Set("removedNodes", js.wrapNodeList(removed))
		record.Set("attributeName", goja.Null())
		record.Set("attributeNamespace", goja.Null())
		record.Set("oldValue", goja.Null())
		if prev != nil {
			record.Set("previousSibling", js.wrapNode(prev))
		} else {
			record.Set("previousSibling", goja.Null())
		}
		if next != nil {
			record.Set("nextSibling", js.wrapNode(next))
		} else {
			record.Set("nextSibling", goja.Null())
		}
		js.mu.Lock()
		js.mutationQueues[obs] = append(js.mutationQueues[obs], record)
		js.mu.Unlock()
		js.triggerMutationMicrotask()
	}
}

func (js *JS) queueMutation(obs *goja.Object, parent, child *nodes.Node, offset int, removal bool) {
	record := js.newMutationRecord()
	record.Set("type", "childList")
	record.Set("target", js.wrapNode(parent))
	record.Set("attributeName", goja.Null())
	record.Set("attributeNamespace", goja.Null())
	record.Set("oldValue", goja.Null())
	if removal {
		record.Set("removedNodes", js.wrapNodeList([]*nodes.Node{child}))
		record.Set("addedNodes", js.wrapNodeList(nil))
	} else {
		record.Set("addedNodes", js.wrapNodeList([]*nodes.Node{child}))
		record.Set("removedNodes", js.wrapNodeList(nil))
	}

	js.mu.Lock()
	var prevSib, nextSib *nodes.Node
	if removal {
		if offset > 0 && offset-1 < len(parent.Children) {
			prevSib = parent.Children[offset-1]
		}
		if offset < len(parent.Children) {
			nextSib = parent.Children[offset]
		}
	} else {
		if offset > 0 && offset-1 < len(parent.Children) {
			prevSib = parent.Children[offset-1]
		}
		if offset+1 < len(parent.Children) {
			nextSib = parent.Children[offset+1]
		}
	}
	js.mu.Unlock()

	if prevSib != nil {
		record.Set("previousSibling", js.wrapNode(prevSib))
	} else {
		record.Set("previousSibling", goja.Null())
	}
	if nextSib != nil {
		record.Set("nextSibling", js.wrapNode(nextSib))
	} else {
		record.Set("nextSibling", goja.Null())
	}

	js.mu.Lock()
	js.mutationQueues[obs] = append(js.mutationQueues[obs], record)
	js.mu.Unlock()

	js.triggerMutationMicrotask()
}

func (js *JS) queueReplacementMutation(parent *nodes.Node, addedNodes, removedNodes []*nodes.Node) {
	js.mu.Lock()
	observers := make([]*goja.Object, len(js.activeObservers))
	copy(observers, js.activeObservers)
	js.mu.Unlock()

	if !js.isMutationObserversSuppressed() {
		for _, obs := range observers {
			if js.isObserving(obs, parent, "childList") {
				record := js.newMutationRecord()
				record.Set("type", "childList")
				record.Set("target", js.wrapNode(parent))
				record.Set("addedNodes", js.wrapNodeList(addedNodes))
				record.Set("removedNodes", js.wrapNodeList(removedNodes))
				record.Set("previousSibling", goja.Null())
				record.Set("nextSibling", goja.Null())

				js.mu.Lock()
				js.mutationQueues[obs] = append(js.mutationQueues[obs], record)
				js.mu.Unlock()

				js.triggerMutationMicrotask()
			}
		}
	}
}

func (js *JS) queueCharacterDataMutation(obs *goja.Object, node *nodes.Node, oldValue string) {
	record := js.newMutationRecord()
	record.Set("type", "characterData")
	record.Set("attributeName", goja.Null())
	record.Set("attributeNamespace", goja.Null())
	record.Set("target", js.wrapNode(node))
	record.Set("addedNodes", js.wrapNodeList(nil))
	record.Set("removedNodes", js.wrapNodeList(nil))
	record.Set("previousSibling", goja.Null())
	record.Set("nextSibling", goja.Null())
	wantOld := false
	js.mu.Lock()
	for _, o := range js.observerTargets[obs] {
		if o.characterDataOldValue {
			wantOld = true
			break
		}
	}
	js.mu.Unlock()
	if wantOld {
		record.Set("oldValue", oldValue)
	} else {
		record.Set("oldValue", goja.Null())
	}

	js.mu.Lock()
	js.mutationQueues[obs] = append(js.mutationQueues[obs], record)
	js.mu.Unlock()

	js.triggerMutationMicrotask()
}

func (js *JS) triggerMutationMicrotask() {
	js.mu.Lock()
	if js.mutationMicrotaskQueued {
		js.mu.Unlock()
		return
	}
	js.mutationMicrotaskQueued = true
	js.mu.Unlock()

	// Deliver observer callbacks through a native promise microtask so their
	// ordering matches other promise jobs (for example an `await` in a WPT
	// test must observe records queued before it).
	vm := js.Runtime
	promiseCtor := vm.Get("Promise").ToObject(vm)
	if resolveFn, ok := goja.AssertFunction(promiseCtor.Get("resolve")); ok {
		if pVal, err := resolveFn(promiseCtor, goja.Undefined()); err == nil && pVal != nil {
			if thenFn, ok := goja.AssertFunction(pVal.ToObject(vm).Get("then")); ok {
				cb := vm.ToValue(func(call goja.FunctionCall) goja.Value {
					js.flushMutations()
					return goja.Undefined()
				})
				if _, err := thenFn(pVal, cb); err == nil {
					return
				}
			}
		}
	}
	js.QueueMicrotask(func() {
		js.flushMutations()
	})
}

func (js *JS) flushMutations() {
	js.mu.Lock()
	js.mutationMicrotaskQueued = false

	type obsRun struct {
		obs     *goja.Object
		records []*goja.Object
	}
	var runs []obsRun
	for _, obs := range js.activeObservers {
		if records, ok := js.mutationQueues[obs]; ok && len(records) > 0 {
			runs = append(runs, obsRun{
				obs:     obs,
				records: records,
			})
			delete(js.mutationQueues, obs)
		}
	}
	js.mu.Unlock()

	for _, run := range runs {
		callback := run.obs.Get("__callback")
		if callback == nil {
			continue
		}
		call, ok := goja.AssertFunction(callback)
		if !ok {
			continue
		}
		func() {
			defer func() {
				if r := recover(); r != nil {
					log.Errorf("MutationObserver callback panic (recovered): %v", r)
				}
			}()
			items := make([]interface{}, len(run.records))
			for i, rec := range run.records {
				items[i] = rec
			}
			_, err := call(run.obs, js.Runtime.NewArray(items...), js.Runtime.ToValue(run.obs))
			if err != nil {
				log.Errorf("MutationObserver callback error: %v", err)
			}
		}()
	}
}

func (js *JS) adjustRange(r *goja.Object, parent, child *nodes.Node, offset int, removal bool) {
	startC := js.unwrapNode(r.Get("__startContainer"))
	endC := js.unwrapNode(r.Get("__endContainer"))
	startOff := int(r.Get("__startOffset").ToInteger())
	endOff := int(r.Get("__endOffset").ToInteger())

	modified := false

	if removal {
		if startC == parent {
			if startOff > offset {
				startOff--
				modified = true
			}
		} else if js.isDescendantOrSelf(startC, child) {
			startC = parent
			startOff = offset
			modified = true
		}

		if endC == parent {
			if endOff > offset {
				endOff--
				modified = true
			}
		} else if js.isDescendantOrSelf(endC, child) {
			endC = parent
			endOff = offset
			modified = true
		}
	} else {
		// Insertion logic
		if startC == parent {
			if startOff > offset {
				startOff++
				modified = true
			}
		}
		if endC == parent {
			if endOff > offset {
				endOff++
				modified = true
			}
		}
	}

	if modified {
		r.Set("__startContainer", js.wrapNode(startC))
		r.Set("__startOffset", startOff)
		r.Set("__endContainer", js.wrapNode(endC))
		r.Set("__endOffset", endOff)
	}
}

// adjustRangesForReplaceData applies the live range adjustments from the
// DOM "replace data" algorithm. Offsets are UTF-16 code units.
func (js *JS) adjustRangesForReplaceData(n *nodes.Node, offset, count, dataLen int) {
	js.mu.Lock()
	ranges := make([]*goja.Object, len(js.activeRanges))
	copy(ranges, js.activeRanges)
	js.mu.Unlock()

	end := offset + count
	delta := dataLen - count
	for _, r := range ranges {
		startC := js.unwrapNode(r.Get("__startContainer"))
		endC := js.unwrapNode(r.Get("__endContainer"))
		startOff := int(r.Get("__startOffset").ToInteger())
		endOff := int(r.Get("__endOffset").ToInteger())
		modified := false
		if startC == n {
			switch {
			case startOff > offset && startOff <= end:
				startOff = offset
				modified = true
			case startOff > end:
				startOff += delta
				modified = true
			}
		}
		if endC == n {
			switch {
			case endOff > offset && endOff <= end:
				endOff = offset
				modified = true
			case endOff > end:
				endOff += delta
				modified = true
			}
		}
		if modified {
			r.Set("__startContainer", js.wrapNode(startC))
			r.Set("__startOffset", startOff)
			r.Set("__endContainer", js.wrapNode(endC))
			r.Set("__endOffset", endOff)
		}
	}
}

// replaceCharacterData implements the DOM "replace data" algorithm for a
// CharacterData node, adjusting live ranges before mutating the node.
func (js *JS) replaceCharacterData(n *nodes.Node, offset, count int, dataU16 []uint16) {
	if n == nil {
		return
	}
	u16 := js.goStrToUtf16(n.Data())
	if offset < 0 {
		offset = 0
	}
	if offset > len(u16) {
		offset = len(u16)
	}
	if count < 0 {
		count = 0
	}
	if offset+count > len(u16) {
		count = len(u16) - offset
	}
	js.adjustRangesForReplaceData(n, offset, count, len(dataU16))
	next := make([]uint16, 0, len(u16)-count+len(dataU16))
	next = append(next, u16[:offset]...)
	next = append(next, dataU16...)
	next = append(next, u16[offset+count:]...)
	n.SetData(js.utf16ToGoStr(next))
}

// adjustRangesForSplitText applies the range steps of CharacterData.splitText.
// It must run after the new sibling has been inserted, because generic
// insertion already shifted ranges whose container is the parent.
func (js *JS) adjustRangesForSplitText(oldNode, newNode, parent *nodes.Node, offset, originalLength, insertionIndex int) {
	js.mu.Lock()
	ranges := make([]*goja.Object, len(js.activeRanges))
	copy(ranges, js.activeRanges)
	js.mu.Unlock()

	for _, r := range ranges {
		startC := js.unwrapNode(r.Get("__startContainer"))
		endC := js.unwrapNode(r.Get("__endContainer"))
		startOff := int(r.Get("__startOffset").ToInteger())
		endOff := int(r.Get("__endOffset").ToInteger())
		modified := false

		if startC == oldNode {
			orig := startOff
			if orig > offset && orig <= originalLength {
				startOff = offset
				modified = true
			}
			if parent != nil && orig > offset {
				startC = newNode
				startOff = orig - offset
				modified = true
			}
		}
		if endC == oldNode {
			orig := endOff
			if orig > offset && orig <= originalLength {
				endOff = offset
				modified = true
			}
			if parent != nil && orig > offset {
				endC = newNode
				endOff = orig - offset
				modified = true
			}
		}
		if parent != nil {
			if startC == parent && startOff == insertionIndex {
				startOff++
				modified = true
			}
			if endC == parent && endOff == insertionIndex {
				endOff++
				modified = true
			}
		}

		if modified {
			r.Set("__startContainer", js.wrapNode(startC))
			r.Set("__startOffset", startOff)
			r.Set("__endContainer", js.wrapNode(endC))
			r.Set("__endOffset", endOff)
		}
	}
}

func (js *JS) isDescendantOrSelf(n, root *nodes.Node) bool {
	for curr := n; curr != nil; curr = curr.ParentNode() {
		if curr == root {
			return true
		}
	}
	return false
}

func (js *JS) DefineAccessorProperty(obj *goja.Object, name string, getter, setter func(goja.FunctionCall) goja.Value) {
	vm := js.Runtime
	var get, set goja.Value
	if getter != nil {
		get = vm.ToValue(getter)
	}
	if setter != nil {
		set = vm.ToValue(setter)
	}
	obj.DefineAccessorProperty(name, get, set, goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (js *JS) DispatchMessage(msg interface{}, origin string, source *goja.Object) {
	js.QueueJob(func() {
		vm := js.Runtime
		window := vm.GlobalObject()
		ev := vm.NewObject()
		if proto, ok := js.protos["Event"]; ok {
			ev.SetPrototype(proto)
		}
		ev.Set("_type", "message")
		ev.Set("data", msg)
		ev.Set("origin", origin)
		if source != nil {
			ev.Set("source", source)
		} else {
			ev.Set("source", goja.Null())
		}
		js.dispatchEventJS(goja.FunctionCall{
			This:      window,
			Arguments: []goja.Value{ev},
		})
	})
}

func (js *JS) updateLocation(resolvedURL *url.URL) {
	vm := js.Runtime
	var locVal goja.Value
	if js.Document != nil {
		if v := js.Document.Get("__location"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
			locVal = v
		}
	}
	if locVal == nil {
		locVal = vm.Get("location")
	}
	if locVal == nil {
		return
	}
	location := locVal.ToObject(vm)
	if location == nil {
		return
	}
	location.Set("href", resolvedURL.String())
	location.Set("protocol", resolvedURL.Scheme+":")
	location.Set("host", resolvedURL.Host)
	location.Set("hostname", resolvedURL.Hostname())
	location.Set("port", resolvedURL.Port())
	path := resolvedURL.Path
	if path == "" {
		path = "/"
	}
	location.Set("pathname", path)
	search := ""
	if resolvedURL.RawQuery != "" {
		search = "?" + resolvedURL.RawQuery
	}
	location.Set("search", search)
	hash := ""
	if resolvedURL.Fragment != "" {
		hash = "#" + resolvedURL.Fragment
	}
	location.Set("hash", hash)
	location.Set("origin", resolvedURL.Scheme+"://"+resolvedURL.Host)
}

func (js *JS) triggerPopstate(state goja.Value) {
	js.QueueJob(func() {
		vm := js.Runtime
		ev := vm.NewObject()
		if proto, ok := js.protos["Event"]; ok {
			ev.SetPrototype(proto)
		}
		ev.Set("_type", "popstate")
		ev.Set("_target", vm.GlobalObject())
		ev.Set("_isTrusted", true)
		ev.Set("state", state)

		js.dispatchEventJS(goja.FunctionCall{
			This:      vm.GlobalObject(),
			Arguments: []goja.Value{ev},
		})
	})
}

func (js *JS) navigateHistory(delta int) {
	js.mu.Lock()
	if delta == 0 {
		js.mu.Unlock()
		return
	}

	newIndex := js.historyIndex + delta
	if newIndex < 0 || newIndex >= len(js.historyStack) {
		js.mu.Unlock()
		return
	}

	js.historyIndex = newIndex
	entry := js.historyStack[newIndex]
	resolvedURL := entry.url
	state := entry.state
	js.mu.Unlock()

	js.updateLocation(resolvedURL)
	js.triggerPopstate(state)
}

func (js *JS) queueAttributeMutation(obs *goja.Object, n *nodes.Node, attr string) {
	record := js.newMutationRecord()
	record.Set("type", "attributes")
	record.Set("target", js.wrapNode(n))
	record.Set("addedNodes", js.wrapNodeList(nil))
	record.Set("removedNodes", js.wrapNodeList(nil))
	record.Set("previousSibling", goja.Null())
	record.Set("nextSibling", goja.Null())
	ns := js.attributeNamespaceForKey(n, attr)
	attr = localNameForKey(attr)
	record.Set("attributeName", attr)
	record.Set("attributeNamespace", goja.Null())
	if ns != "" {
		record.Set("attributeNamespace", ns)
	}
	oldValue := goja.Null()
	js.mu.Lock()
	wantOld := false
	if targets, ok := js.observerTargets[obs]; ok {
		for _, o := range targets {
			if o.attributeOldValue {
				wantOld = true
				break
			}
		}
	}
	if wantOld && js.pendingAttrOld != nil {
		if m := js.pendingAttrOld[n]; m != nil {
			if v, ok := m[attr]; ok {
				oldValue = js.Runtime.ToValue(v)
				delete(m, attr)
				if len(m) == 0 {
					delete(js.pendingAttrOld, n)
				}
			}
		}
	}
	js.mu.Unlock()
	record.Set("oldValue", oldValue)

	js.mu.Lock()
	js.mutationQueues[obs] = append(js.mutationQueues[obs], record)
	js.mu.Unlock()

	js.triggerMutationMicrotask()
}

// OnBeforeAttributeChange captures the old attribute value for observers that
// requested attributeOldValue.
func (js *JS) OnBeforeAttributeChange(n *nodes.Node, key, oldValue string) {
	if n == nil || js.isMutationObserversSuppressed() {
		return
	}
	js.mu.Lock()
	observers := make([]*goja.Object, len(js.activeObservers))
	copy(observers, js.activeObservers)
	js.mu.Unlock()
	for _, obs := range observers {
		if !js.isObserving(obs, n, "attributes") {
			continue
		}
		want := false
		js.mu.Lock()
		for _, o := range js.observerTargets[obs] {
			if o.attributeOldValue {
				want = true
				break
			}
		}
		js.mu.Unlock()
		if want {
			js.setPendingAttributeOld(n, key, oldValue)
		}
	}
}

// localNameForKey strips a namespace prefix from an attribute key.
func localNameForKey(key string) string {
	if i := strings.LastIndex(key, ":"); i >= 0 {
		return key[i+1:]
	}
	return key
}

func (js *JS) setPendingAttributeOld(n *nodes.Node, attr, old string) {
	if n == nil {
		return
	}
	js.mu.Lock()
	if js.pendingAttrOld == nil {
		js.pendingAttrOld = make(map[*nodes.Node]map[string]string)
	}
	m := js.pendingAttrOld[n]
	if m == nil {
		m = make(map[string]string)
		js.pendingAttrOld[n] = m
	}
	m[attr] = old
	js.mu.Unlock()
}

func (js *JS) noteStyleInsertionBeforeInsert(n *nodes.Node) {
	if n == nil || n.Type() != html.ElementNode || !strings.EqualFold(n.Data(), "style") {
		return
	}
	title := strings.TrimSpace(n.Attr("title"))
	if title == "" {
		return
	}
	doc := n.OwnerDocument()
	if doc == nil {
		return
	}
	js.mu.Lock()
	defer js.mu.Unlock()
	if js.preferredStyleTitle == nil {
		js.preferredStyleTitle = make(map[*nodes.Node]string)
	}
	if _, ok := js.preferredStyleTitle[doc]; ok {
		return
	}
	found := false
	doc.Traverse(func(_ int, cur *nodes.Node) {
		if found || cur.Type() != html.ElementNode {
			return
		}
		if strings.EqualFold(cur.Data(), "style") && strings.TrimSpace(cur.Attr("title")) != "" {
			found = true
		}
	})
	if !found {
		js.preferredStyleTitle[doc] = title
	}
}

func (js *JS) setInlinePropertyBaseURL(n *nodes.Node, prop string) {
	if n == nil {
		return
	}
	base := js.documentBaseURL(js.documentForStyles())
	if base == nil {
		return
	}
	js.mu.Lock()
	if js.inlinePropertyBaseURL == nil {
		js.inlinePropertyBaseURL = make(map[*nodes.Node]map[string]string)
	}
	m := js.inlinePropertyBaseURL[n]
	if m == nil {
		m = make(map[string]string)
		js.inlinePropertyBaseURL[n] = m
	}
	m[prop] = base.String()
	js.mu.Unlock()
}

func (js *JS) inlinePropertyBaseURLFor(n *nodes.Node, prop string) string {
	if n == nil {
		return ""
	}
	js.mu.Lock()
	base := ""
	if m := js.inlinePropertyBaseURL[n]; m != nil {
		base = m[prop]
	}
	js.mu.Unlock()
	if base != "" {
		return base
	}
	if b := js.documentBaseURL(js.documentForStyles()); b != nil {
		base = b.String()
		js.mu.Lock()
		if js.inlinePropertyBaseURL == nil {
			js.inlinePropertyBaseURL = make(map[*nodes.Node]map[string]string)
		}
		m := js.inlinePropertyBaseURL[n]
		if m == nil {
			m = make(map[string]string)
			js.inlinePropertyBaseURL[n] = m
		}
		m[prop] = base
		js.mu.Unlock()
	}
	return base
}

// beginScriptBatch starts a DOM insertion operation whose scripts must run
// only after the insertion has completed.
func (js *JS) beginScriptBatch() {
	js.mu.Lock()
	js.scriptBatchDepth++
	js.mu.Unlock()
}

func (js *JS) endScriptBatch() {
	js.mu.Lock()
	if js.scriptBatchDepth > 0 {
		js.scriptBatchDepth--
	}
	depth := js.scriptBatchDepth
	js.mu.Unlock()
	if depth == 0 {
		js.flushInsertedScripts()
	}
}

// queueInsertionSteps records the post-insertion steps for the inserted
// subtree in tree order. Scripts execute and iframes get their browsing
// context created only after the whole insertion completes.
func (js *JS) queueInsertionSteps(root *nodes.Node) {
	var walk func(*nodes.Node)
	walk = func(n *nodes.Node) {
		if n == nil || n.Type() != html.ElementNode {
			if n != nil {
				for _, c := range n.Children {
					walk(c)
				}
			}
			return
		}
		tag := strings.ToLower(n.Data())
		switch tag {
		case "script":
			js.queueInsertionStep(n, 's')
		case "iframe":
			js.markPendingFrames(n)
			js.queueInsertionStep(n, 'f')
		case "meta":
			js.queueInsertionStep(n, 'm')
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(root)
}

func (js *JS) queueInsertionStep(n *nodes.Node, kind byte) {
	if n == nil {
		return
	}
	js.mu.Lock()
	if js.pendingInsertionSeen == nil {
		js.pendingInsertionSeen = make(map[*nodes.Node]bool)
	}
	if js.pendingInsertionSeen[n] {
		js.mu.Unlock()
		return
	}
	js.pendingInsertionSeen[n] = true
	js.pendingInsertionSteps = append(js.pendingInsertionSteps, insertionStep{node: n, kind: kind})
	js.mu.Unlock()
}

// markPendingFrames marks iframes in the subtree as awaiting their insertion
// steps, so contentWindow is null until then.
func (js *JS) markPendingFrames(root *nodes.Node) {
	var walk func(*nodes.Node)
	walk = func(n *nodes.Node) {
		if n == nil {
			return
		}
		if n.Type() == html.ElementNode && strings.EqualFold(n.Data(), "iframe") {
			js.mu.Lock()
			if js.pendingFrameNodes == nil {
				js.pendingFrameNodes = make(map[*nodes.Node]bool)
			}
			js.pendingFrameNodes[n] = true
			js.mu.Unlock()
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(root)
}

// isPendingFrame reports whether n is an iframe whose insertion steps have not
// run yet.
func (js *JS) isPendingFrame(n *nodes.Node) bool {
	js.mu.Lock()
	defer js.mu.Unlock()
	return js.pendingFrameNodes[n]
}

// flushInsertedScripts runs queued post-insertion steps in tree order.
func (js *JS) flushInsertedScripts() {
	for {
		js.mu.Lock()
		if len(js.pendingInsertionSteps) == 0 {
			js.pendingInsertionSeen = nil
			js.pendingFrameNodes = nil
			js.mu.Unlock()
			return
		}
		steps := js.pendingInsertionSteps
		js.pendingInsertionSteps = nil
		js.pendingInsertionSeen = nil
		js.mu.Unlock()
		for _, step := range steps {
			switch step.kind {
			case 's':
				js.maybeExecuteScript(step.node)
			case 'f':
				if !js.isConnectedNode(step.node) {
					continue
				}
				js.mu.Lock()
				delete(js.pendingFrameNodes, step.node)
				js.mu.Unlock()
				if wrapper, ok := js.nodeCache[step.node]; ok && wrapper != nil {
					wrapper.Get("contentWindow")
				}
			case 'm':
				js.processMetaInsertion(step.node)
			}
		}
	}
}

// processMetaInsertion applies the post-insertion steps of a meta element.
func (js *JS) processMetaInsertion(n *nodes.Node) {
	if n == nil || n.Type() != html.ElementNode || !js.isConnectedNode(n) {
		return
	}
	if strings.EqualFold(n.Attr("name"), "referrer") {
		js.mu.Lock()
		js.referrerPolicy = asciiLower(strings.TrimSpace(n.Attr("content")))
		js.mu.Unlock()
	}
	if strings.EqualFold(strings.TrimSpace(n.Attr("http-equiv")), "default-style") {
		content := strings.TrimSpace(n.Attr("content"))
		doc := n.OwnerDocument()
		if doc != nil {
			js.mu.Lock()
			if js.preferredStyleTitle == nil {
				js.preferredStyleTitle = make(map[*nodes.Node]string)
			}
			js.preferredStyleTitle[doc] = content
			js.mu.Unlock()
			js.refreshDocumentStyles()
			js.markDirty()
		}
	}
}

// registerActiveRange adds r to the set of live ranges adjusted on mutations.
func (js *JS) registerActiveRange(r *goja.Object, selection bool) {
	if r == nil {
		return
	}
	if selection {
		r.Set("__isSelectionRange", true)
	}
	js.mu.Lock()
	js.activeRanges = append(js.activeRanges, r)
	js.mu.Unlock()
}
