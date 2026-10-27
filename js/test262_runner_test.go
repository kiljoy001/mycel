package js

import (
	"context"
	"fmt"
	"io/ioutil"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel"
	log "github.com/psilva261/mycel/logger"
)

const test262Root = "/home/scott/Repo/test262"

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
	absDir := filepath.Join(test262Root, dir)
	files, err := ioutil.ReadDir(absDir)
	if err != nil {
		t.Skipf("test262 %s not found", dir)
	}

	for _, f := range files {
		relPath := filepath.Join(dir, f.Name())
		if f.IsDir() {
			t.Run(f.Name(), func(t *testing.T) {
				runTest262Batch(t, relPath)
			})
		} else if strings.HasSuffix(f.Name(), ".js") {
			t.Run(f.Name(), func(t *testing.T) {
				runTest262(t, relPath)
			})
		}
	}
}

func runTest262(t *testing.T, relPath string) {
	if strings.HasPrefix(relPath, "/") {
		relPath = relPath[1:]
	}

	absPath := filepath.Join(test262Root, relPath)
	if _, err := ioutil.ReadFile(absPath); err != nil {
		t.Skipf("test262 file not found: %s", absPath)
	}

	data, err := ioutil.ReadFile(absPath)
	if err != nil {
		t.Fatalf("Failed to read %s: %v", absPath, err)
	}

	dir := filepath.Dir(absPath)
	harnessFiles := []string{"assert.js", "propertyHelper.js", "sta.js"}
	harnessCode := make(map[string]string)
	for _, f := range harnessFiles {
		harnessPath := filepath.Join(test262Root, "harness", f)
		if hc, err := ioutil.ReadFile(harnessPath); err == nil {
			harnessCode[f] = string(hc)
		}
	}

	fetcher := &test262Fetcher{
		ctx:    context.Background(),
		origin: "http://localhost/",
		fs:     dir,
	}
	s, _, _, err := Start(fetcher, nil)
	if err != nil {
		t.Fatalf("Start error: %v", err)
	}

	s.Runtime.Set("BigInt", s.Runtime.Get("BigInt"))
	s.Runtime.Set("Map", s.Runtime.Get("Map"))
	s.Runtime.Set("Set", s.Runtime.Get("Set"))
	s.Runtime.Set("Symbol", s.Runtime.Get("Symbol"))

	for name, code := range harnessCode {
		if _, err := s.Runtime.RunString(code); err != nil {
			log.Printf("Warning: failed to load harness %s: %v", name, err)
		}
	}

	s.Runtime.RunString(`
		if (typeof $262 === "undefined") {
			$262 = {
				createRealm: function() {
					return { global: globalThis };
				},
				detachArrayBuffer: function() {},
				agent: {
					getReport: function() { return null; },
					report: function() {},
					start: function() {},
					receiveBroadcast: function() {},
					sleep: function() {},
					waitUntil: function() {},
					tryYield: function() {},
					trySleep: function() {},
					broadcast: function() {},
					safeBroadcast: function() {},
					safeBroadcastAsync: async function() {},
					setTimeout: setTimeout,
					timeouts: { small: 50, large: 250, huge: 1000, yield: 5 }
				}
			};
		}
		Object.defineProperty(globalThis, "$262", { value: $262 });
	`)

	includes := extractIncludes(string(data))
	for _, inc := range includes {
		incPath := filepath.Join(test262Root, "harness", inc)
		if hc, err := ioutil.ReadFile(incPath); err == nil {
			if _, err := s.Runtime.RunString(string(hc)); err != nil {
				log.Printf("Warning: failed to load include %s: %v", inc, err)
			}
		}
	}

	esVersion := extractESVersion(string(data))
	if esVersion >= 2020 {
		for _, sym := range []string{"BigInt", "Map", "Set", "WeakMap", "WeakSet"} {
			if v := s.Runtime.Get(sym); v != nil && !goja.IsUndefined(v) {
				s.Runtime.RunString(fmt.Sprintf(`Object.defineProperty(globalThis, "%s", { value: %s });`, sym, sym))
			}
		}
	}

	jsCode := extractJSCode(string(data))
	_, err = s.Runtime.RunString(jsCode)
	if err != nil {
		t.Errorf("FAIL: %s - %v", relPath, err)
	}
}

func extractIncludes(content string) []string {
	var includes []string
	for _, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(line, "includes:") {
			parts := strings.SplitN(strings.TrimPrefix(line, "includes:"), "]", 2)
			if len(parts) >= 1 {
				for _, f := range strings.Split(parts[0], ",") {
					f = strings.TrimSpace(f)
					f = strings.Trim(f, "[] ")
					if f != "" {
						includes = append(includes, f)
					}
				}
			}
		}
	}
	return includes
}

func extractESVersion(content string) int {
	for _, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(line, "esid:") || strings.HasPrefix(line, "es6id:") {
			return 6
		}
		if strings.Contains(line, "ES6") || strings.Contains(line, "ES2015") {
			return 2015
		}
		if strings.Contains(line, "ES2016") || strings.Contains(line, "ES7") {
			return 2016
		}
		if strings.Contains(line, "ES2017") || strings.Contains(line, "ES8") {
			return 2017
		}
		if strings.Contains(line, "ES2018") || strings.Contains(line, "ES9") {
			return 2018
		}
		if strings.Contains(line, "ES2019") || strings.Contains(line, "ES10") {
			return 2019
		}
		if strings.Contains(line, "ES2020") || strings.Contains(line, "ES11") {
			return 2020
		}
		if strings.Contains(line, "ES2021") || strings.Contains(line, "ES12") {
			return 2021
		}
		if strings.Contains(line, "ES2022") || strings.Contains(line, "ES13") {
			return 2022
		}
	}
	return 5
}

func extractJSCode(content string) string {
	var inInfo bool
	var codeLines []string
	lines := strings.Split(content, "\n")

	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "info:") {
			inInfo = true
			continue
		}
		if inInfo && strings.HasPrefix(strings.TrimSpace(line), "---") {
			inInfo = false
			continue
		}
		if strings.HasPrefix(strings.TrimSpace(line), "---") {
			for j := i + 1; j < len(lines); j++ {
				if strings.HasPrefix(strings.TrimSpace(lines[j]), "//") ||
					strings.HasPrefix(strings.TrimSpace(lines[j]), "/*") ||
					strings.TrimSpace(lines[j]) == "" {
					continue
				}
				codeLines = append(codeLines, lines[j:]...)
				break
			}
			break
		}
	}

	var sb strings.Builder
	inMultiline := false
	for _, line := range codeLines {
		if strings.Contains(line, "/*") {
			inMultiline = true
		}
		if !inMultiline {
			sb.WriteString(line)
			sb.WriteString("\n")
		}
		if strings.Contains(line, "*/") {
			inMultiline = false
		}
	}

	return sb.String()
}

type test262Fetcher struct {
	ctx    interface{}
	origin string
	fs     string
}

func (f *test262Fetcher) Ctx() context.Context               { return nil }
func (f *test262Fetcher) Origin() *url.URL                   { return nil }
func (f *test262Fetcher) LinkedUrl(string) (*url.URL, error) { return nil, nil }
func (f *test262Fetcher) Get(*url.URL) ([]byte, mycel.ContentType, error) {
	return nil, mycel.ContentType{}, nil
}
func (f *test262Fetcher) Fetch(method string, u *url.URL, body []byte, headers map[string]string) (buf []byte, contentType mycel.ContentType, status int, statusText string, err error) {
	return nil, mycel.ContentType{}, 200, "OK", nil
}
func (f *test262Fetcher) Cookie() string                           { return "" }
func (f *test262Fetcher) SetCookie(string)                         {}
func (f *test262Fetcher) SetOpener(mycel.Fetcher)                  {}
func (f *test262Fetcher) GetOpener() mycel.Fetcher                 { return nil }
func (f *test262Fetcher) OpenWindow(string) (mycel.Fetcher, error) { return nil, nil }
func (f *test262Fetcher) Navigate(string)                          {}
func (f *test262Fetcher) PostMessage(interface{}, string)          {}
func (f *test262Fetcher) Close() error                             { return nil }
