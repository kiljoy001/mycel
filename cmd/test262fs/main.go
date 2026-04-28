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
	test262Root = flag.String("test262", "/home/scott/Repo/test262", "test262 root directory")
	dbPath      = flag.String("db", "/var/lib/mycel/test262.db", "SQLite database path")
	testListPath = flag.String("tests", "/home/scott/Repo/mycel/all_test262_tests.txt", "Test list file")
	workers     = flag.Int("workers", 4, "Number of parallel test workers")
	skipPatterns = []string{
		"/TypedArray/",
		"/Atomics/",
		"/SharedArrayBuffer/",
		"/SIMD/",
		"/FinalizationRegistry/",
		"/WeakRef/",
		"/PrivateFields/",
		"/Class/",
		"/AsyncIterator/",
		"/Decorator/",
	}
)

type Test262FS struct {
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
	log.SetPrefix("test262fs: ")

	os.MkdirAll(filepath.Dir(*dbPath), 0755)

	db, err := sql.Open("sqlite3", *dbPath)
	if err != nil {
		log.Fatalf("failed to open db: %v", err)
	}
	defer db.Close()

	initDB(db)

	t := &Test262FS{
		db:      db,
		stopCh:  make(chan struct{}),
		ctlPipe: make(chan string, 1),
	}

	t.loadTestList()
	t.fsys, t.root = t.createFS()

	go t.runControlLoop()

	log.Printf("test262 file server starting on 0.0.0.0:9998...")
	if err := go9p.Serve("0.0.0.0:9998", t.fsys.Server()); err != nil {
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
	w *Test262FS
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

func (t *Test262FS) createFS() (*fs.FS, *fs.StaticDir) {
	filesys, root := fs.NewFS("glenda", "glenda", 0555)

	ctlF := fs.NewStaticFile(filesys.NewStat("ctl", "glenda", "glenda", 0666), []byte("ready\n"))
	root.AddChild(&ctlFile{StaticFile: ctlF, w: t})

	root.AddChild(fs.NewDynamicFile(filesys.NewStat("status", "glenda", "glenda", 0444), t.genStatus))

	root.AddChild(&dynDir{
		BaseFile:    fs.NewBaseFile(filesys.NewStat("tests", "glenda", "glenda", 0555|proto.DMDIR)),
		genChildren: t.genTestsDir,
	})

	return filesys, root
}

func (t *Test262FS) genStatus() []byte {
	t.mu.RLock()
	running := t.running
	idx := t.testIdx
	total := t.totalTests
	t.mu.RUnlock()

	var passed, failed, runningCnt, skipped int
	t.db.QueryRow("SELECT COUNT(*) FROM tests WHERE status = 'passed'").Scan(&passed)
	t.db.QueryRow("SELECT COUNT(*) FROM tests WHERE status = 'failed'").Scan(&failed)
	t.db.QueryRow("SELECT COUNT(*) FROM tests WHERE status = 'running'").Scan(&runningCnt)
	t.db.QueryRow("SELECT COUNT(*) FROM tests WHERE status = 'skipped'").Scan(&skipped)

	return []byte(fmt.Sprintf("running: %v\nprogress: %d/%d\npassed: %d\nfailed: %d\nskipped: %d\nrunningJobs: %d\n",
		running, idx, total, passed, failed, skipped, runningCnt))
}

func (t *Test262FS) genTestsDir() []fs.FSNode {
	_, total := 0, t.getTotalTests()
	if total == 0 {
		return nil
	}
	return t.queryTestsDir(100)
}

func (t *Test262FS) getTotalTests() int {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.totalTests
}

func (t *Test262FS) queryTestsDir(limit int) []fs.FSNode {
	rows, err := t.db.Query("SELECT id, test_path, status, passed, failed, total, error FROM tests ORDER BY id LIMIT ?", limit)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var nodes []fs.FSNode
	for rows.Next() {
		nodes = append(nodes, t.scanTestDirRow(rows))
	}
	return nodes
}

func (t *Test262FS) scanTestDirRow(rows *sql.Rows) fs.FSNode {
	var id int64
	var testPath, status string
	var passed, failed, total int
	var errorMsg sql.NullString

	rows.Scan(&id, &testPath, &status, &passed, &failed, &total, &errorMsg)

	name := fmt.Sprintf("%06d", id)
	dir := fs.NewStaticDir(t.fsys.NewStat(name, "glenda", "glenda", 0555))

	sfile := testPath + "\n" + status + "\n"
	if errorMsg.Valid {
		sfile += errorMsg.String + "\n"
	}
	dir.AddChild(fs.NewStaticFile(t.fsys.NewStat("status", "glenda", "glenda", 0444), []byte(sfile)))

	if passed > 0 || failed > 0 {
		dir.AddChild(fs.NewStaticFile(t.fsys.NewStat("result", "glenda", "glenda", 0444),
			[]byte(fmt.Sprintf("passed:%d failed:%d total:%d\n", passed, failed, total))))
	}
	return dir
}

func (t *Test262FS) runControlLoop() {
	for {
		select {
		case cmd := <-t.ctlPipe:
			t.handleControl(strings.TrimSpace(cmd))
		case <-t.stopCh:
			return
		}
	}
}

func (t *Test262FS) handleControl(cmd string) {
	switch cmd {
	case "start":
		t.startTests()
	case "stop":
		t.stopTests()
	case "restart":
		t.restartTests()
	}
}

func (t *Test262FS) startTests() {
	t.mu.Lock()
	if t.running {
		t.mu.Unlock()
		return
	}
	t.running = true
	t.mu.Unlock()

	go t.runTests()
}

func (t *Test262FS) stopTests() {
	t.mu.Lock()
	t.running = false
	t.mu.Unlock()
}

func (t *Test262FS) restartTests() {
	t.mu.Lock()
	t.testIdx = 0
	t.running = true
	t.mu.Unlock()

	t.db.Exec("UPDATE tests SET status = 'pending' WHERE status IN ('passed', 'failed')")
	go t.runTests()
}

func (t *Test262FS) runTests() {
	var wg sync.WaitGroup
	testCh := make(chan string, *workers*2)

	for i := 0; i < *workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for testPath := range testCh {
				t.mu.RLock()
				running := t.running
				t.mu.RUnlock()
				if !running {
					break
				}
				t.runTest(testPath)
			}
		}()
	}

	for {
		t.mu.RLock()
		if !t.running || t.testIdx >= t.totalTests {
			t.mu.RUnlock()
			break
		}
		idx := t.testIdx
		t.mu.RUnlock()

		testPath := t.getTestPath(idx)

		t.mu.Lock()
		t.testIdx++
		t.mu.Unlock()

		testCh <- testPath
	}

	close(testCh)
	wg.Wait()

	t.mu.Lock()
	t.running = false
	t.mu.Unlock()
}

func (t *Test262FS) getTestPath(idx int) string {
	var path string
	t.db.QueryRow("SELECT test_path FROM tests WHERE id = ?", idx+1).Scan(&path)
	return path
}

func (t *Test262FS) runTest(testPath string) {
	for _, pat := range skipPatterns {
		if strings.Contains(testPath, pat) {
			t.db.Exec("UPDATE tests SET status = 'skipped' WHERE test_path = ?", testPath)
			log.Printf("Skipping test (unimplemented feature): %s", testPath)
			return
		}
	}

	start := time.Now()

	t.db.Exec("UPDATE tests SET status = 'running', retries = retries + 1, started_at = ? WHERE test_path = ?",
		time.Now(), testPath)

	passed, failed, total, errStr := t.runMycelTest(testPath)
	duration := time.Since(start).Seconds()

	status := "passed"
	if errStr != "" || failed > 0 {
		status = "failed"
	}

	t.db.Exec(`UPDATE tests SET status = ?, passed = ?, failed = ?, total = ?, duration = ?, error = ?, ended_at = ? WHERE test_path = ?`,
		status, passed, failed, total, duration, errStr, time.Now(), testPath)

	log.Printf("Test %s: %d/%d passed (%.2fs)", testPath, passed, total, duration)
}

func (t *Test262FS) runMycelTest(testPath string) (passed, failed, total int, errStr string) {
	testName := filepath.Base(testPath)
	testName = strings.TrimSuffix(testName, ".js")
	testName = "TestTest262/" + testName

	cmd := exec.Command("/home/scott/Repo/mycel/js.test", "-test.v", "-test.run", testName)
	cmd.Dir = "/home/scott/Repo/mycel"
	output, err := cmd.CombinedOutput()

	if err != nil {
		return 0, 0, 0, string(output)
	}

	passed, failed, total = t.parseTestOutput(string(output))
	return
}

func (t *Test262FS) parseTestOutput(output string) (passed, failed, total int) {
	for _, line := range strings.Split(output, "\n") {
		p, f := t.parseTestLine(line)
		passed += p
		failed += f
		total += p + f
	}
	if total == 0 {
		total = passed + failed
	}
	return
}

func (t *Test262FS) parseTestLine(line string) (passed, failed int) {
	switch {
	case strings.Contains(line, "PASS:"):
		return 1, 0
	case strings.Contains(line, "FAIL:"):
		return 0, 1
	}
	return 0, 0
}

func (t *Test262FS) loadTestList() {
	data, err := os.ReadFile(*testListPath)
	if err != nil {
		log.Printf("failed to read test list: %v", err)
		return
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	for _, line := range strings.Split(string(data), "\n") {
		if t.addTestFromLine(line) {
			if t.shouldSkip("/"+line) {
				t.db.Exec("UPDATE tests SET status = 'skipped' WHERE test_path = ?", "/"+line)
			}
			t.totalTests++
		}
	}

	log.Printf("Loaded %d tests from %s", t.totalTests, *testListPath)
}

func (t *Test262FS) addTestFromLine(line string) bool {
	line = strings.TrimSpace(line)
	if line == "" {
		return false
	}
	_, err := t.db.Exec("INSERT OR IGNORE INTO tests (test_path) VALUES (?)", "/"+line)
	return err == nil
}

func (t *Test262FS) shouldSkip(testPath string) bool {
	for _, pat := range skipPatterns {
		if strings.Contains(testPath, pat) {
			return true
		}
	}
	var status string
	t.db.QueryRow("SELECT status FROM tests WHERE test_path = ?", testPath).Scan(&status)
	return status == "skipped"
}