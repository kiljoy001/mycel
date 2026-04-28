package main

import (
	"database/sql"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"github.com/knusbaum/go9p"
	"github.com/knusbaum/go9p/fs"
	"github.com/knusbaum/go9p/proto"
)

var (
	wptRoot      = flag.String("wpt", "/home/scott/Repo/wpt", "WPT root directory")
	dbPath       = flag.String("db", "/var/lib/mycel/wpt.db", "SQLite database path")
	testListPath = flag.String("tests", "/home/scott/Repo/mycel/all_wpt_tests.txt", "Test list file")
	workers      = flag.Int("workers", 4, "Number of parallel test workers")
	skipPatterns = []string{
		"/IndexedDB/",
		"/bluetooth/",
		"/payment-request/",
		"/payment-method-",
		"/payment-handler/",
		"/WebCodecs/",
		"/webcodecs/",
		"/WebUSB/",
		"/webusb/",
		"/WebXR/",
		"/webxr/",
		"/WebAudio/",
		"/webaudio/",
		"/WebRTC/",
		"/webrtc/",
		"/mediacapture-streams/",
		"/mediainfo/",
		"/midi/",
		"/serial/",
		"/usb/",
	}
)

type WPTFS struct {
	fsys       *fs.FS
	root       *fs.StaticDir
	db         *sql.DB
	mu         sync.RWMutex
	running    bool
	stopCh     chan struct{}
	testIdx    int
	totalTests int
	ctlPipe    chan string
}

func main() {
	flag.Parse()

	log.SetFlags(0)
	log.SetPrefix("wptfs: ")

	os.MkdirAll(filepath.Dir(*dbPath), 0755)

	db, err := sql.Open("sqlite3", *dbPath)
	if err != nil {
		log.Fatalf("failed to open db: %v", err)
	}
	defer db.Close()

	initDB(db)

	wpt := &WPTFS{
		db:      db,
		stopCh:  make(chan struct{}),
		ctlPipe: make(chan string, 1),
	}

	wpt.loadTestList()
	wpt.fsys, wpt.root = wpt.createFS()

	go wpt.runControlLoop()

	log.Printf("WPT file server starting on 0.0.0.0:9999...")
	if err := go9p.Serve("0.0.0.0:9999", wpt.fsys.Server()); err != nil {
		log.Fatalf("Serve failed: %v", err)
	}
}

func initDB(db *sql.DB) {
	schema := `
	CREATE TABLE IF NOT EXISTS tests (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		test_path TEXT UNIQUE NOT NULL,
		status TEXT DEFAULT 'pending',
		passed INTEGER DEFAULT 0,
		failed INTEGER DEFAULT 0,
		total INTEGER DEFAULT 0,
		duration REAL DEFAULT 0,
		error TEXT,
		retries INTEGER DEFAULT 0,
		started_at DATETIME,
		ended_at DATETIME,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS runs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		start_time DATETIME DEFAULT CURRENT_TIMESTAMP,
		end_time DATETIME,
		total_tests INTEGER,
		passed_tests INTEGER,
		failed_tests INTEGER,
		status TEXT DEFAULT 'running'
	);

	CREATE INDEX IF NOT EXISTS idx_tests_status ON tests(status);
	CREATE INDEX IF NOT EXISTS idx_tests_path ON tests(test_path);
	`
	db.Exec(schema)
}

type ctlFile struct {
	*fs.StaticFile
	w *WPTFS
}

func (c *ctlFile) Write(fid uint64, offset uint64, data []byte) (uint32, error) {
	c.w.ctlPipe <- string(data)
	return uint32(len(data)), nil
}

type dynDir struct {
	*fs.BaseFile
	genChildren func() []fs.FSNode
}

func (d *dynDir) Children() map[string]fs.FSNode {
	m := make(map[string]fs.FSNode)
	for _, n := range d.genChildren() {
		m[n.Stat().Name] = n
	}
	return m
}

func (d *dynDir) AddChild(n fs.FSNode) error   { return nil }
func (d *dynDir) DeleteChild(name string) error { return nil }

func (w *WPTFS) createFS() (*fs.FS, *fs.StaticDir) {
	filesys, root := fs.NewFS("glenda", "glenda", 0555)

	ctlF := fs.NewStaticFile(filesys.NewStat("ctl", "glenda", "glenda", 0666), []byte("ready\n"))
	root.AddChild(&ctlFile{StaticFile: ctlF, w: w})

	root.AddChild(fs.NewDynamicFile(filesys.NewStat("status", "glenda", "glenda", 0444), w.genStatus))

	root.AddChild(&dynDir{
		BaseFile:    fs.NewBaseFile(filesys.NewStat("tests", "glenda", "glenda", 0555|proto.DMDIR)),
		genChildren: w.genTestsDir,
	})

	return filesys, root
}

func (w *WPTFS) genStatus() []byte {
	w.mu.RLock()
	running := w.running
	idx := w.testIdx
	total := w.totalTests
	w.mu.RUnlock()

	var passed, failed, runningCnt, skipped int
	w.db.QueryRow("SELECT COUNT(*) FROM tests WHERE status = 'passed'").Scan(&passed)
	w.db.QueryRow("SELECT COUNT(*) FROM tests WHERE status = 'failed'").Scan(&failed)
	w.db.QueryRow("SELECT COUNT(*) FROM tests WHERE status = 'running'").Scan(&runningCnt)
	w.db.QueryRow("SELECT COUNT(*) FROM tests WHERE status = 'skipped'").Scan(&skipped)

	return []byte(fmt.Sprintf("running: %v\nprogress: %d/%d\npassed: %d\nfailed: %d\nskipped: %d\nrunningJobs: %d\n",
		running, idx, total, passed, failed, skipped, runningCnt))
}

func (w *WPTFS) genTestsDir() []fs.FSNode {
	_, total := 0, w.getTotalTests()
	if total == 0 {
		return nil
	}
	return w.queryTestsDir(100)
}

func (w *WPTFS) getTotalTests() int {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.totalTests
}

func (w *WPTFS) queryTestsDir(limit int) []fs.FSNode {
	rows, err := w.db.Query("SELECT id, test_path, status, passed, failed, total, error FROM tests ORDER BY id LIMIT ?", limit)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var nodes []fs.FSNode
	for rows.Next() {
		nodes = append(nodes, w.scanTestDirRow(rows))
	}
	return nodes
}

func (w *WPTFS) scanTestDirRow(rows *sql.Rows) fs.FSNode {
	var id int64
	var testPath, status string
	var passed, failed, total int
	var errorMsg sql.NullString

	rows.Scan(&id, &testPath, &status, &passed, &failed, &total, &errorMsg)

	name := fmt.Sprintf("%06d", id)
	dir := fs.NewStaticDir(w.fsys.NewStat(name, "glenda", "glenda", 0555))

	sfile := testPath + "\n" + status + "\n"
	if errorMsg.Valid {
		sfile += errorMsg.String + "\n"
	}
	dir.AddChild(fs.NewStaticFile(w.fsys.NewStat("status", "glenda", "glenda", 0444), []byte(sfile)))

	if passed > 0 || failed > 0 {
		dir.AddChild(fs.NewStaticFile(w.fsys.NewStat("result", "glenda", "glenda", 0444),
			[]byte(fmt.Sprintf("passed:%d failed:%d total:%d\n", passed, failed, total))))
	}
	return dir
}

func (w *WPTFS) runControlLoop() {
	for {
		select {
		case cmd := <-w.ctlPipe:
			w.handleControl(strings.TrimSpace(cmd))
		case <-w.stopCh:
			return
		}
	}
}

func (w *WPTFS) handleControl(cmd string) {
	switch cmd {
	case "start":
		w.startTests()
	case "stop":
		w.stopTests()
	case "restart":
		w.restartTests()
	}
}

func (w *WPTFS) startTests() {
	w.mu.Lock()
	if w.running {
		w.mu.Unlock()
		return
	}
	w.running = true
	w.mu.Unlock()

	go w.runTests()
}

func (w *WPTFS) stopTests() {
	w.mu.Lock()
	w.running = false
	w.mu.Unlock()
}

func (w *WPTFS) restartTests() {
	w.mu.Lock()
	w.testIdx = 0
	w.running = true
	w.mu.Unlock()

	w.db.Exec("UPDATE tests SET status = 'pending' WHERE status IN ('passed', 'failed')")
	go w.runTests()
}

func (w *WPTFS) runTests() {
	var wg sync.WaitGroup
	testCh := make(chan string, *workers*2)

	for i := 0; i < *workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for testPath := range testCh {
				w.mu.RLock()
				running := w.running
				w.mu.RUnlock()
				if !running {
					break
				}
				w.runTest(testPath)
			}
		}()
	}

	for {
		w.mu.RLock()
		if !w.running || w.testIdx >= w.totalTests {
			w.mu.RUnlock()
			break
		}
		idx := w.testIdx
		w.mu.RUnlock()

		testPath := w.getTestPath(idx)

		w.mu.Lock()
		w.testIdx++
		w.mu.Unlock()

		testCh <- testPath
	}

	close(testCh)
	wg.Wait()

	w.mu.Lock()
	w.running = false
	w.mu.Unlock()
}

func (w *WPTFS) getTestPath(idx int) string {
	var path string
	w.db.QueryRow("SELECT test_path FROM tests WHERE id = ?", idx+1).Scan(&path)
	return path
}

func (w *WPTFS) runTest(testPath string) {
	for _, pat := range skipPatterns {
		if strings.Contains(testPath, pat) {
			w.db.Exec("UPDATE tests SET status = 'skipped' WHERE test_path = ?", testPath)
			log.Printf("Skipping test (unimplemented feature): %s", testPath)
			return
		}
	}

	start := time.Now()

	w.db.Exec("UPDATE tests SET status = 'running', retries = retries + 1, started_at = ? WHERE test_path = ?",
		time.Now(), testPath)

	passed, failed, total, errStr := w.runMycelTest(testPath)
	duration := time.Since(start).Seconds()

	status := "passed"
	if errStr != "" || failed > 0 {
		status = "failed"
	}

	w.db.Exec(`UPDATE tests SET status = ?, passed = ?, failed = ?, total = ?, duration = ?, error = ?, ended_at = ? WHERE test_path = ?`,
		status, passed, failed, total, duration, errStr, time.Now(), testPath)

	log.Printf("Test %s: %d/%d passed (%.2fs)", testPath, passed, total, duration)
}

func (w *WPTFS) runMycelTest(testPath string) (passed, failed, total int, errStr string) {
	cmd := exec.Command("/home/scott/Repo/mycel/js.test", "-test.v", "-test.run", "TestWPT.*/"+filepath.Base(testPath))
	cmd.Dir = "/home/scott/Repo/mycel"
	output, err := cmd.CombinedOutput()

	if err != nil {
		return 0, 0, 0, string(output)
	}

	passed, failed, total = w.parseTestOutput(string(output))
	return
}

func (w *WPTFS) parseTestOutput(output string) (passed, failed, total int) {
	for _, line := range strings.Split(output, "\n") {
		p, f := w.parseTestLine(line)
		passed += p
		failed += f
		total += p + f
	}
	if total == 0 {
		total = passed + failed
	}
	return
}

func (w *WPTFS) parseTestLine(line string) (passed, failed int) {
	switch {
	case strings.Contains(line, "PASS:"):
		return 1, 0
	case strings.Contains(line, "FAIL:"):
		return 0, 1
	}
	return 0, 0
}

func (w *WPTFS) loadTestList() {
	data, err := os.ReadFile(*testListPath)
	if err != nil {
		log.Printf("failed to read test list: %v", err)
		return
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	for _, line := range strings.Split(string(data), "\n") {
		if w.addTestFromLine(line) {
			if w.shouldSkip("/" + line) {
				w.db.Exec("UPDATE tests SET status = 'skipped' WHERE test_path = ?", "/"+line)
			}
			w.totalTests++
		}
	}

	log.Printf("Loaded %d tests from %s", w.totalTests, *testListPath)
}

func (w *WPTFS) addTestFromLine(line string) bool {
	line = strings.TrimSpace(line)
	if line == "" {
		return false
	}
	_, err := w.db.Exec("INSERT OR IGNORE INTO tests (test_path) VALUES (?)", "/"+line)
	return err == nil
}

func (w *WPTFS) shouldSkip(testPath string) bool {
	for _, pat := range skipPatterns {
		if strings.Contains(testPath, pat) {
			return true
		}
	}
	var status string
	w.db.QueryRow("SELECT status FROM tests WHERE test_path = ?", testPath).Scan(&status)
	return status == "skipped"
}