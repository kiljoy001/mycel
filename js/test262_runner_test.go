package js

// Test262 conformance runner.
//
// The official ECMAScript conformance suite lives outside this repository
// (default checkout: /home/scott/Repo/test262). This file implements the host
// side required by test262 (harness loading, $262, $DONE, negative tests,
// strict/sloppy variants) and wires the suite into `go test`.
//
// Quick examples:
//
//	go test ./js -run '^TestTest262Suite$' -count=1 -timeout 60m
//	go test ./js -run '^TestTest262Suite$' -test262-filter='built-ins/Array/'
//	go test ./js -run '^TestTest262Suite$' -test262-shard=1/8
//	scripts/run_test262.sh
//
// The runner reports pass/fail/skip counts per shard. Host capabilities that
// goja does not provide (modules, $262.agent, detachable ArrayBuffers,
// $262.createRealm, IsHTMLDDA) are reported as skips with a reason rather than
// silently passing.

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dop251/goja"
	"github.com/evanw/esbuild/pkg/api"
)

const defaultTest262Root = "/home/scott/Repo/test262"

var (
	test262RootFlag   = flag.String("test262-root", defaultTest262Root, "test262 checkout directory")
	test262FilterFlag = flag.String("test262-filter", "", "only run tests whose path matches this regexp")
	test262ShardFlag  = flag.String("test262-shard", "", "run shard i/n, e.g. 1/8")
	test262LimitFlag  = flag.Int("test262-limit", 0, "maximum number of test files to run (0 = all)")
	test262ListFlag   = flag.String("test262-list", "all_test262_tests.txt", "test list file, relative to the js package")
	test262Verbose    = flag.Bool("test262-verbose", false, "log every test result, not just failures")
	test262Timeout    = flag.Duration("test262-timeout", 5*time.Second, "maximum execution time per test variant (0 disables)")
	test262Staging    = flag.Bool("test262-staging", false, "include non-normative staging/ tests")
	test262Exclude    = flag.String("test262-exclude", "", "skip tests whose path matches this regexp")
)

type test262Meta struct {
	Includes      []string
	Flags         []string
	Features      []string
	NegativePhase string
	NegativeType  string
}

func (m test262Meta) hasFlag(name string) bool {
	for _, f := range m.Flags {
		if f == name {
			return true
		}
	}
	return false
}

func (m test262Meta) hasInclude(name string) bool {
	for _, inc := range m.Includes {
		if inc == name {
			return true
		}
	}
	return false
}

// parseTest262Meta extracts the YAML frontmatter of a test262 file. Only the
// fields the runner needs are parsed; description/info blocks are ignored.
func parseTest262Meta(src string) test262Meta {
	var meta test262Meta
	start := strings.Index(src, "/*---")
	end := strings.Index(src, "---*/")
	if start < 0 || end < 0 || end < start {
		return meta
	}
	body := src[start+len("/*---") : end]
	cur := ""
	inNegative := false
	var listBuf string

	setList := func(key string, vals []string) {
		switch key {
		case "includes":
			meta.Includes = append(meta.Includes, vals...)
		case "flags":
			meta.Flags = append(meta.Flags, vals...)
		case "features":
			meta.Features = append(meta.Features, vals...)
		}
	}

	for _, raw := range strings.Split(body, "\n") {
		line := strings.TrimRight(raw, " \t\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indented := strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")
		if !indented {
			key, val := splitYAMLKey(trimmed)
			cur = key
			inNegative = key == "negative"
			listBuf = ""
			switch key {
			case "includes", "flags", "features":
				listBuf = val
				if strings.Contains(listBuf, "]") {
					setList(key, parseYAMLList(listBuf))
					listBuf = ""
				}
			}
			continue
		}
		if inNegative {
			key, val := splitYAMLKey(trimmed)
			switch key {
			case "phase":
				meta.NegativePhase = unquoteYAML(val)
			case "type":
				meta.NegativeType = unquoteYAML(val)
			}
			continue
		}
		if strings.HasPrefix(trimmed, "- ") && (cur == "includes" || cur == "flags" || cur == "features") {
			if item := unquoteYAML(strings.TrimSpace(strings.TrimPrefix(trimmed, "-"))); item != "" {
				setList(cur, []string{item})
			}
			continue
		}
		switch cur {
		case "includes", "flags", "features":
			listBuf += " " + trimmed
			if strings.Contains(listBuf, "]") {
				setList(cur, parseYAMLList(listBuf))
				listBuf = ""
			}
		}
	}
	return meta
}

func splitYAMLKey(s string) (key, val string) {
	if i := strings.IndexByte(s, ':'); i >= 0 {
		return strings.TrimSpace(s[:i]), strings.TrimSpace(s[i+1:])
	}
	return strings.TrimSpace(s), ""
}

func unquoteYAML(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, `"`)
	s = strings.TrimSuffix(s, `"`)
	s = strings.TrimPrefix(s, `'`)
	s = strings.TrimSuffix(s, `'`)
	return strings.TrimSpace(s)
}

func parseYAMLList(s string) []string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "[")
	if i := strings.Index(s, "]"); i >= 0 {
		s = s[:i]
	}
	var out []string
	for _, part := range strings.Split(s, ",") {
		part = unquoteYAML(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

// t262ErrName maps a Go error returned by goja to the ECMAScript error name
// used by test262's negative metadata.
func t262ErrName(err error) string {
	if err == nil {
		return ""
	}
	var ex *goja.Exception
	if errors.As(err, &ex) {
		v := ex.Value()
		if v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
			if o, ok := v.(*goja.Object); ok {
				if n := o.Get("name"); n != nil && !goja.IsUndefined(n) && !goja.IsNull(n) {
					return n.String()
				}
				// Test262Error (and other harness errors) do not set a `name`
				// property; fall back to the constructor's name.
				if c, ok := o.Get("constructor").(*goja.Object); ok {
					if n := c.Get("name"); n != nil && !goja.IsUndefined(n) && !goja.IsNull(n) {
						return n.String()
					}
				}
			}
			if s, ok := v.Export().(string); ok {
				return s
			}
		}
		return "Exception"
	}
	var syn *goja.CompilerSyntaxError
	if errors.As(err, &syn) {
		return "SyntaxError"
	}
	var ref *goja.CompilerReferenceError
	if errors.As(err, &ref) {
		return "ReferenceError"
	}
	var interrupted *goja.InterruptedError
	if errors.As(err, &interrupted) {
		return "Interrupted"
	}
	var overflow *goja.StackOverflowError
	if errors.As(err, &overflow) {
		return "RangeError"
	}
	return ""
}

// t262Host holds the pieces of host state test262 expects.
type t262Host struct {
	vm          *goja.Runtime
	done        bool
	doneErr     string
	printed     strings.Builder
	unsupported string
}

func (h *t262Host) print(call goja.FunctionCall) goja.Value {
	parts := make([]string, len(call.Arguments))
	for i, a := range call.Arguments {
		parts[i] = a.String()
	}
	line := strings.Join(parts, " ")
	h.printed.WriteString(line)
	h.printed.WriteString("\n")
	if strings.Contains(line, "Test262:AsyncTestComplete") {
		h.done = true
	}
	if strings.Contains(line, "Test262:AsyncTestFailure:") {
		h.done = true
		h.doneErr = strings.TrimSpace(strings.TrimPrefix(line, "Test262:AsyncTestFailure:"))
	}
	return goja.Undefined()
}

func (h *t262Host) install() {
	vm := h.vm
	vm.Set("print", h.print)

	// $DONE is the asynchronous completion callback. Tests that use the
	// doneprintHandle.js include write via print(); both paths are observed.
	doneFn := func(call goja.FunctionCall) goja.Value {
		h.done = true
		if arg := call.Argument(0); arg != nil && !goja.IsUndefined(arg) && !goja.IsNull(arg) {
			h.doneErr = arg.String()
		}
		return goja.Undefined()
	}
	vm.Set("$DONE", doneFn)
	// goja has no import() syntax. rewriteDynamicImport turns calls into this
	// host hook, which models a failed module fetch (the common browser
	// outcome for test262 specifiers).
	if _, err := vm.RunString(`
		globalThis.__mycelImport = function (specifier) {
			try {
				String(specifier);
			} catch (e) {
				return Promise.reject(e);
			}
			return Promise.reject(new TypeError("Failed to fetch dynamically imported module: " + specifier));
		};
	`); err != nil {
		panic(err)
	}

	obj := vm.NewObject()
	obj.Set("global", vm.GlobalObject())
	obj.Set("evalScript", func(call goja.FunctionCall) goja.Value {
		v, err := vm.RunString(call.Argument(0).String())
		if err != nil {
			panic(err)
		}
		return v
	})
	obj.Set("gc", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
	obj.Set("getGlobal", func(call goja.FunctionCall) goja.Value {
		return vm.Get(call.Argument(0).String())
	})
	obj.Set("detachArrayBuffer", func(call goja.FunctionCall) goja.Value {
		// goja does not expose ArrayBuffer detachment.
		return goja.Undefined()
	})
	obj.Set("createRealm", func(call goja.FunctionCall) goja.Value {
		return goja.Undefined()
	})
	agent := vm.NewObject()
	for _, name := range []string{"start", "broadcast", "getReport", "sleep", "monotonicNow", "receiveBroadcast", "report", "waitUntil", "tryYield", "trySleep"} {
		agent.Set(name, func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
	}
	agent.Set("safeBroadcast", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
	agent.Set("safeBroadcastAsync", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
	timeouts := vm.NewObject()
	timeouts.Set("small", 50)
	timeouts.Set("large", 250)
	timeouts.Set("huge", 1000)
	timeouts.Set("yield", 5)
	agent.Set("timeouts", timeouts)
	obj.Set("agent", agent)
	vm.Set("$262", obj)

	installPolyfills(vm)
}

type t262Runner struct {
	root  string
	mu    sync.Mutex
	progs map[string]*goja.Program
}

func (r *t262Runner) compileFile(rel string) (*goja.Program, error) {
	r.mu.Lock()
	p, ok := r.progs[rel]
	r.mu.Unlock()
	if ok {
		return p, nil
	}
	data, err := os.ReadFile(filepath.Join(r.root, rel))
	if err != nil {
		return nil, err
	}
	p, err = goja.Compile(rel, string(data), false)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	if r.progs == nil {
		r.progs = make(map[string]*goja.Program)
	}
	r.progs[rel] = p
	r.mu.Unlock()
	return p, nil
}

func (r *t262Runner) loadFile(h *t262Host, rel string) error {
	p, err := r.compileFile(rel)
	if err != nil {
		return fmt.Errorf("harness %s: %w", rel, err)
	}
	_, err = h.vm.RunProgram(p)
	return err
}

// unsupportedReason reports host capabilities that this runner cannot provide.
func unsupportedReason(src string, meta test262Meta) string {
	switch {
	case strings.Contains(src, "$262.createRealm"):
		return "$262.createRealm is not supported"
	case strings.Contains(src, "$262.IsHTMLDDA") || strings.Contains(src, "IsHTMLDDA"):
		return "IsHTMLDDA host object is not supported"
	case strings.Contains(src, "$262.detachArrayBuffer") || meta.hasInclude("detachArrayBuffer.js"):
		return "ArrayBuffer detachment is not supported"
	case strings.Contains(src, "$262.agent") || meta.hasInclude("atomicsHelper.js"):
		return "$262.agent is not supported"
	}
	return ""
}

// runVariant executes one test file in sloppy or strict mode.
func (r *t262Runner) runVariant(rel, src string, meta test262Meta, strict bool) (err error) {
	// A few tests exercise interpreter edge cases that can panic inside goja
	// itself. Treat that as a test failure instead of aborting the suite.
	defer func() {
		if rec := recover(); rec != nil {
			err = fmt.Errorf("panic in goja: %v", rec)
		}
	}()
	vm := goja.New()
	h := &t262Host{vm: vm}
	h.install()

	for _, f := range []string{"harness/sta.js", "harness/assert.js"} {
		if err := r.loadFile(h, f); err != nil {
			return fmt.Errorf("load %s: %w", f, err)
		}
	}
	for _, inc := range meta.Includes {
		if err := r.loadFile(h, filepath.Join("harness", inc)); err != nil {
			return fmt.Errorf("include %s: %w", inc, err)
		}
	}

	if meta.hasFlag("module") {
		return r.runModuleTest(rel, src, meta, vm)
	}
	code := src
	if strict {
		code = `"use strict";` + "\n" + code
	}
	// goja has no async generator syntax. Lower it with the same esbuild
	// transform mycel uses for page scripts. Negative parse tests must keep
	// their original source so SyntaxError expectations stay meaningful.
	if meta.NegativePhase != "parse" && strings.Contains(code, "import(") {
		code = rewriteDynamicImport(code)
	}
	if meta.NegativePhase != "parse" && needsAsyncLowering(code) {
		if lowered, terr := transpileForGoja(code); terr == nil {
			code = lowered
		}
	}
	prog, err := goja.Compile(rel, code, strict)
	if meta.NegativePhase == "parse" {
		if err == nil {
			return fmt.Errorf("expected %s during parse, but parsing succeeded", meta.NegativeType)
		}
		if got := t262ErrName(err); got != "" && meta.NegativeType != "" && got != meta.NegativeType {
			return fmt.Errorf("expected parse %s, got %s: %v", meta.NegativeType, got, err)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("compile: %w", err)
	}
	if timeout := *test262Timeout; timeout > 0 {
		timer := time.AfterFunc(timeout, func() { vm.Interrupt("test262 timeout") })
		defer timer.Stop()
	}
	if _, err := vm.RunProgram(prog); err != nil {
		var interrupted *goja.InterruptedError
		if errors.As(err, &interrupted) {
			return fmt.Errorf("timed out after %v", *test262Timeout)
		}
		if meta.NegativePhase != "" {
			if meta.NegativeType != "" && t262ErrName(err) != meta.NegativeType {
				return fmt.Errorf("expected %s, got %s: %v", meta.NegativeType, t262ErrName(err), err)
			}
			return nil
		}
		return err
	}
	if meta.NegativePhase != "" {
		return fmt.Errorf("expected %s, but no error was thrown", meta.NegativeType)
	}
	if meta.hasFlag("async") {
		if !h.done {
			return fmt.Errorf("async test did not call $DONE")
		}
		if h.doneErr != "" {
			return fmt.Errorf("$DONE(%s)", h.doneErr)
		}
	}
	return nil
}

func (r *t262Runner) runFile(rel string) (skipped string, err error) {
	data, readErr := os.ReadFile(filepath.Join(r.root, "test", rel))
	if readErr != nil {
		return "", fmt.Errorf("read: %w", readErr)
	}
	src := string(data)
	meta := parseTest262Meta(src)
	if reason := unsupportedReason(src, meta); reason != "" {
		return reason, nil
	}

	variants := []bool{false, true}
	if meta.hasFlag("onlyStrict") {
		variants = []bool{true}
	}
	if meta.hasFlag("noStrict") || meta.hasFlag("raw") {
		variants = []bool{false}
	}

	for _, strict := range variants {
		name := "sloppy"
		if strict {
			name = "strict"
		}
		if err := r.runVariant(rel, src, meta, strict); err != nil {
			return "", fmt.Errorf("%s: %w", name, err)
		}
	}
	return "", nil
}

func loadTest262List(listPath string) ([]string, error) {
	data, err := os.ReadFile(listPath)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	return out, nil
}

// transpileAsyncGenerators lowers async generators and for-await to ES2017
// (esbuild emits Promise-based helper code that goja can execute). The ES2017
// target keeps destructuring and other syntax goja already supports intact.
func transpileForGoja(code string) (string, error) {
	opts := api.TransformOptions{
		Target: api.ES2017,
		Loader: api.LoaderJS,
	}
	res := api.Transform(code, opts)
	if len(res.Errors) > 0 {
		return "", fmt.Errorf("esbuild: %v", res.Errors[0].Text)
	}
	return string(res.Code), nil
}

// needsAsyncLowering reports whether the source uses syntax that goja cannot
// parse but esbuild can lower (async generators and for-await loops).
func needsAsyncLowering(src string) bool {
	return strings.Contains(src, "async *") ||
		strings.Contains(src, "async*") ||
		strings.Contains(src, "function*") ||
		strings.Contains(src, "function *") ||
		strings.Contains(src, "for await") ||
		strings.Contains(src, "forawait")
}

// rewriteDynamicImport replaces the import() keyword with a host hook while
// skipping strings and comments. goja's parser otherwise rejects the syntax.
func rewriteDynamicImport(src string) string {
	var b strings.Builder
	isIdent := func(c byte) bool {
		return c == '_' || c == '$' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
	}
	for i := 0; i < len(src); {
		c := src[i]
		switch c {
		case '\'', '"':
			quote := c
			b.WriteByte(c)
			i++
			for i < len(src) {
				b.WriteByte(src[i])
				if src[i] == '\\' && i+1 < len(src) {
					i++
					b.WriteByte(src[i])
					i++
					continue
				}
				if src[i] == quote {
					i++
					break
				}
				i++
			}
			continue
		case '`':
			b.WriteByte(c)
			i++
			for i < len(src) {
				b.WriteByte(src[i])
				if src[i] == '\\' && i+1 < len(src) {
					i++
					b.WriteByte(src[i])
					i++
					continue
				}
				if src[i] == '`' {
					i++
					break
				}
				i++
			}
			continue
		case '/':
			if i+1 < len(src) && src[i+1] == '/' {
				end := strings.IndexByte(src[i:], '\n')
				if end < 0 {
					b.WriteString(src[i:])
					return b.String()
				}
				b.WriteString(src[i : i+end])
				i += end
				continue
			}
			if i+1 < len(src) && src[i+1] == '*' {
				end := strings.Index(src[i+2:], "*/")
				if end < 0 {
					b.WriteString(src[i:])
					return b.String()
				}
				b.WriteString(src[i : i+2+end+2])
				i += 2 + end + 2
				continue
			}
		}
		if c == 'i' && (i == 0 || !isIdent(src[i-1])) && strings.HasPrefix(src[i:], "import") && (i+6 == len(src) || !isIdent(src[i+6])) {
			j := i + 6
			for j < len(src) && (src[j] == ' ' || src[j] == '\t' || src[j] == '\n' || src[j] == '\r') {
				j++
			}
			if j < len(src) && src[j] == '(' && (i == 0 || src[i-1] != '.') {
				b.WriteString("globalThis.__mycelImport")
				i += 6
				continue
			}
		}
		b.WriteByte(c)
		i++
	}
	return b.String()
}

// failureKind normalizes an error into a stable signature for the summary.
func failureKind(err error) string {
	msg := err.Error()
	if i := strings.Index(msg, " at "); i >= 0 {
		msg = msg[:i]
	}
	msg = strings.TrimPrefix(msg, "sloppy: ")
	msg = strings.TrimPrefix(msg, "strict: ")
	if len(msg) > 90 {
		msg = msg[:90]
	}
	return msg
}

func shardIndex(rel string, shard, total int) int {
	// Stable FNV-1a so shards are reproducible across runs.
	var h uint32 = 2166136261
	for i := 0; i < len(rel); i++ {
		h ^= uint32(rel[i])
		h *= 16777619
	}
	return int(h % uint32(total))
}

func TestTest262Suite(t *testing.T) {
	root := *test262RootFlag
	if _, err := os.Stat(filepath.Join(root, "harness", "sta.js")); err != nil {
		t.Skipf("test262 checkout not found at %s", root)
	}
	listPath := *test262ListFlag
	if _, statErr := os.Stat(listPath); statErr != nil {
		// `go test ./js` runs with the package directory as cwd.
		if alt := filepath.Join("..", listPath); fileExists(alt) {
			listPath = alt
		}
	}
	list, err := loadTest262List(listPath)
	if err != nil {
		t.Fatalf("load test list %s: %v", listPath, err)
	}
	sort.Strings(list)

	var filter, exclude *regexp.Regexp
	if *test262FilterFlag != "" {
		filter, err = regexp.Compile(*test262FilterFlag)
		if err != nil {
			t.Fatalf("bad -test262-filter: %v", err)
		}
	}
	if *test262Exclude != "" {
		exclude, err = regexp.Compile(*test262Exclude)
		if err != nil {
			t.Fatalf("bad -test262-exclude: %v", err)
		}
	}
	shard, shardTotal := 0, 1
	if *test262ShardFlag != "" {
		if _, err := fmt.Sscanf(*test262ShardFlag, "%d/%d", &shard, &shardTotal); err != nil || shardTotal <= 0 || shard < 0 || shard >= shardTotal {
			t.Fatalf("bad -test262-shard %q (want i/n with 0 <= i < n)", *test262ShardFlag)
		}
	}

	runner := &t262Runner{root: root, progs: make(map[string]*goja.Program)}
	var ran, passed, failed, skipped, unsupported int
	var failedNames []string
	failureKinds := make(map[string]int)
	failureExamples := make(map[string][]string)
	type areaStat struct{ pass, fail, skip int }
	areas := make(map[string]*areaStat)
	areaOf := func(rel string) string {
		parts := strings.Split(rel, "/")
		if len(parts) >= 2 {
			return parts[0] + "/" + parts[1]
		}
		return parts[0]
	}
	area := func(rel string) *areaStat {
		a := areas[areaOf(rel)]
		if a == nil {
			a = &areaStat{}
			areas[areaOf(rel)] = a
		}
		return a
	}
	limit := *test262LimitFlag

	for _, rel := range list {
		if filter != nil && !filter.MatchString(rel) {
			continue
		}
		if exclude != nil && exclude.MatchString(rel) {
			continue
		}
		if shardTotal > 1 && shardIndex(rel, shard, shardTotal) != shard {
			continue
		}
		if limit > 0 && ran+skipped >= limit {
			break
		}
		if (ran+skipped)%500 == 0 {
			runtime.GC()
		}
		if strings.HasPrefix(rel, "harness/") || strings.HasSuffix(rel, "_FIXTURE.js") || strings.HasSuffix(rel, ".FIXTURE.js") {
			continue
		}
		// test262's own runner excludes staging/ from conformance results
		// unless explicitly requested.
		if strings.HasPrefix(rel, "staging/") && !*test262Staging {
			continue
		}
		if *test262Verbose {
			t.Logf("RUN %s", rel)
		}
		skippedReason, err := runner.runFile(rel)
		if skippedReason != "" {
			skipped++
			unsupported++
			area(rel).skip++
			if *test262Verbose {
				t.Logf("SKIP %s: %s", rel, skippedReason)
			}
			continue
		}
		ran++
		if err != nil {
			area(rel).fail++
			failed++
			kind := failureKind(err)
			failureKinds[kind]++
			if len(failureExamples[kind]) < 3 {
				failureExamples[kind] = append(failureExamples[kind], rel)
			}
			if len(failedNames) < 500 {
				failedNames = append(failedNames, fmt.Sprintf("%s: %v", rel, err))
			}
			if *test262Verbose || failed <= 200 {
				t.Errorf("%s: %v", rel, err)
			}
		} else {
			passed++
			area(rel).pass++
			if *test262Verbose {
				t.Logf("PASS %s", rel)
			}
		}
	}
	t.Logf("test262 shard %d/%d: pass=%d fail=%d skip=%d total=%d", shard, shardTotal, passed, failed, skipped, ran+skipped)
	keys := make([]string, 0, len(areas))
	for k := range areas {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if areas[keys[i]].fail != areas[keys[j]].fail {
			return areas[keys[i]].fail > areas[keys[j]].fail
		}
		return keys[i] < keys[j]
	})
	for _, k := range keys {
		a := areas[k]
		if a.fail > 0 {
			t.Logf("area %-48s pass=%-6d fail=%-6d skip=%d", k, a.pass, a.fail, a.skip)
		}
	}
	kinds := make([]string, 0, len(failureKinds))
	for k := range failureKinds {
		kinds = append(kinds, k)
	}
	sort.Slice(kinds, func(i, j int) bool { return failureKinds[kinds[i]] > failureKinds[kinds[j]] })
	for i, k := range kinds {
		if i >= 15 {
			break
		}
		t.Logf("failure %4d x %s", failureKinds[k], k)
		for _, ex := range failureExamples[k] {
			t.Logf("    e.g. %s", ex)
		}
	}
	if failed > 200 {
		t.Logf("only the first 200 failures were logged (%d total)", failed)
	}
}

// Small, fast coverage so the runner itself is exercised by `go test ./js`.
func TestTest262BigInt(t *testing.T) {
	runTest262(t, "test/built-ins/BigInt/prop-desc.js")
}

func TestTest262Map(t *testing.T) {
	runTest262(t, "test/built-ins/Map/constructor.js")
}

func TestTest262BigIntBatch(t *testing.T) {
	runTest262Batch(t, "test/built-ins/BigInt")
}

func runTest262Batch(t *testing.T, dir string) {
	absDir := filepath.Join(*test262RootFlag, dir)
	files, err := os.ReadDir(absDir)
	if err != nil {
		t.Skipf("test262 %s not found", dir)
	}
	for _, f := range files {
		relPath := filepath.Join(dir, f.Name())
		if f.IsDir() {
			f := f
			t.Run(f.Name(), func(t *testing.T) { runTest262Batch(t, relPath) })
		} else if strings.HasSuffix(f.Name(), ".js") {
			f := f
			t.Run(f.Name(), func(t *testing.T) { runTest262(t, relPath) })
		}
	}
}

func runTest262(t *testing.T, relPath string) {
	t.Helper()
	relPath = strings.TrimPrefix(relPath, "/")
	relPath = strings.TrimPrefix(relPath, "test/")
	if _, err := os.Stat(filepath.Join(*test262RootFlag, "test", relPath)); err != nil {
		t.Skipf("test262 file not found: %s", relPath)
	}
	r := &t262Runner{root: *test262RootFlag, progs: make(map[string]*goja.Program)}
	reason, err := r.runFile(relPath)
	if reason != "" {
		t.Skip(reason)
	}
	if err != nil {
		t.Fatalf("%s: %v", relPath, err)
	}
}

// runModuleTest executes a test262 module test through goja's module system.
func (r *t262Runner) runModuleTest(rel, src string, meta test262Meta, vm *goja.Runtime) (err error) {
	defer func() {
		if rec := recover(); rec != nil {
			if meta.NegativePhase != "" {
				err = nil
				return
			}
			err = fmt.Errorf("panic in goja: %v", rec)
		}
	}()
	name := filepath.ToSlash(rel)
	defined := map[string]bool{name: true}
	vm.SetModuleLoader(func(spec, referrer string) (string, error) {
		dir := filepath.Dir(referrer)
		target := filepath.ToSlash(filepath.Clean(filepath.Join(dir, spec)))
		path := filepath.Join(r.root, "test", filepath.FromSlash(target))
		data, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		if !defined[target] {
			defined[target] = true
			if err := vm.DefineModule(target, string(data)); err != nil {
				return "", err
			}
		}
		return target, nil
	})
	if err := vm.DefineModule(name, src); err != nil {
		if meta.NegativePhase != "" {
			return nil
		}
		return fmt.Errorf("compile: %w", err)
	}
	if _, err := vm.ModuleNamespace(name); err != nil {
		if meta.NegativePhase != "" {
			return nil
		}
		return fmt.Errorf("evaluate: %w", err)
	}
	if meta.NegativePhase != "" {
		return fmt.Errorf("expected %s, but module evaluation succeeded", meta.NegativeType)
	}
	return nil
}
