package main

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

func setupTestDB(t *testing.T) (*sql.DB, func()) {
	dbPath := filepath.Join(os.TempDir(), "wptfs_test_"+t.Name()+".db")
	db, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatalf("failed to open db: %v", err)
	}
	initDB(db)
	return db, func() {
		db.Close()
		os.Remove(dbPath)
	}
}

func TestWPTFSCreate(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	wpt := &WPTFS{
		db:      db,
		stopCh:  make(chan struct{}),
		ctlPipe: make(chan string, 1),
	}

	loadTestListStr(wpt, []string{
		"/dom/nodes/test1.html",
		"/dom/nodes/test2.html",
		"/xhr/test3.html",
	})

	if wpt.totalTests != 3 {
		t.Errorf("expected 3 tests, got %d", wpt.totalTests)
	}

	var count int
	db.QueryRow("SELECT COUNT(*) FROM tests").Scan(&count)
	if count != 3 {
		t.Errorf("expected 3 tests in DB, got %d", count)
	}
}

func loadTestListStr(wpt *WPTFS, lines []string) {
	wpt.mu.Lock()
	defer wpt.mu.Unlock()

	wpt.totalTests = 0
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		_, err := wpt.db.Exec("INSERT OR IGNORE INTO tests (test_path) VALUES (?)", line)
		if err == nil {
			wpt.totalTests++
		}
	}
}

func TestWPTFSControlStartStop(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	db.Exec("INSERT INTO tests (test_path) VALUES (?)", "/test1.html")
	db.Exec("INSERT INTO tests (test_path) VALUES (?)", "/test2.html")

	wpt := &WPTFS{
		db:         db,
		stopCh:     make(chan struct{}),
		ctlPipe:    make(chan string, 1),
		totalTests: 2,
	}

	go wpt.runControlLoop()
	time.Sleep(10 * time.Millisecond)

	select {
	case wpt.ctlPipe <- "start":
	default:
		t.Fatal("failed to send start command")
	}
	time.Sleep(50 * time.Millisecond)

	wpt.mu.RLock()
	running := wpt.running
	wpt.mu.RUnlock()

	if !running {
		t.Error("expected running to be true after start")
	}

	select {
	case wpt.ctlPipe <- "stop":
	default:
		t.Fatal("failed to send stop command")
	}
	time.Sleep(50 * time.Millisecond)

	wpt.mu.RLock()
	running = wpt.running
	wpt.mu.RUnlock()

	if running {
		t.Error("expected running to be false after stop")
	}

	close(wpt.stopCh)
}

func TestWPTFSConcurrentWrites(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	wpt := &WPTFS{
		db:      db,
		stopCh:  make(chan struct{}),
		ctlPipe: make(chan string, 10),
	}

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				wpt.mu.Lock()
				wpt.testIdx = j
				wpt.running = (j % 2) == 0
				wpt.mu.Unlock()
			}
		}()
	}
	wg.Wait()

	if wpt.testIdx != 99 {
		t.Errorf("expected testIdx to be 99, got %d", wpt.testIdx)
	}
}

func TestWPTFSDatabaseIsolation(t *testing.T) {
	dbPath := filepath.Join(os.TempDir(), "wptfs_isolation_test.db")
	defer os.Remove(dbPath)

	db1, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatalf("failed to open db1: %v", err)
	}
	defer db1.Close()

	db2, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatalf("failed to open db2: %v", err)
	}
	defer db2.Close()

	initDB(db1)

	_, err = db1.Exec("INSERT OR IGNORE INTO tests (test_path) VALUES (?)", "/test/path1")
	if err != nil {
		t.Fatalf("failed to insert: %v", err)
	}

	var count int
	db2.QueryRow("SELECT COUNT(*) FROM tests").Scan(&count)

	if count != 1 {
		t.Errorf("expected 1 test in db2, got %d", count)
	}
}

func TestWPTFSStatusGen(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	db.Exec("INSERT INTO tests (test_path, status) VALUES (?, ?)", "/test1.html", "pending")
	db.Exec("INSERT INTO tests (test_path, status) VALUES (?, ?)", "/test2.html", "passed")
	db.Exec("INSERT INTO tests (test_path, status) VALUES (?, ?)", "/test3.html", "failed")

	wpt := &WPTFS{
		db:         db,
		stopCh:     make(chan struct{}),
		ctlPipe:    make(chan string, 1),
		testIdx:    50,
		totalTests: 100,
		running:    true,
	}

	status := string(wpt.genStatus())
	if !strings.Contains(status, "running: true") {
		t.Error("status should contain running: true")
	}
	if !strings.Contains(status, "progress: 50/100") {
		t.Error("status should contain progress: 50/100")
	}
	if !strings.Contains(status, "passed: 1") {
		t.Error("status should contain passed: 1")
	}
	if !strings.Contains(status, "failed: 1") {
		t.Error("status should contain failed: 1")
	}
}

func TestWPTFSGetTestPath(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	db.Exec("INSERT INTO tests (test_path) VALUES (?)", "/dom/nodes/test1.html")
	db.Exec("INSERT INTO tests (test_path) VALUES (?)", "/dom/nodes/test2.html")
	db.Exec("INSERT INTO tests (test_path) VALUES (?)", "/dom/nodes/test3.html")

	wpt := &WPTFS{
		db:         db,
		stopCh:     make(chan struct{}),
		ctlPipe:    make(chan string, 1),
		testIdx:    0,
		totalTests: 3,
	}

	path := wpt.getTestPath(0)
	if path != "/dom/nodes/test1.html" {
		t.Errorf("expected /dom/nodes/test1.html, got %s", path)
	}
}

func TestWPTFSRestart(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	db.Exec("INSERT INTO tests (test_path, status) VALUES (?, ?)", "/test1.html", "passed")

	wpt := &WPTFS{
		db:         db,
		stopCh:     make(chan struct{}),
		ctlPipe:    make(chan string, 1),
		testIdx:    10,
		totalTests: 2,
		running:    false,
	}

	wpt.handleControl("restart")

	wpt.mu.RLock()
	running := wpt.running
	idx := wpt.testIdx
	wpt.mu.RUnlock()

	if !running {
		t.Error("expected running to be true after restart")
	}
	if idx != 0 {
		t.Errorf("expected testIdx to be reset to 0, got %d", idx)
	}

	var status string
	db.QueryRow("SELECT status FROM tests WHERE test_path = ?", "/test1.html").Scan(&status)
	if status != "pending" {
		t.Errorf("expected status to be pending, got %s", status)
	}
}

func TestWPTFSHandleControl(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	tests := []struct {
		cmd    string
		expRun bool
	}{
		{"start", true},
		{"stop", false},
	}

	for _, tc := range tests {
		wpt := &WPTFS{
			db:         db,
			stopCh:     make(chan struct{}),
			ctlPipe:    make(chan string, 1),
			testIdx:    50,
			running:    false,
		}

		wpt.handleControl(tc.cmd)

		wpt.mu.RLock()
		running := wpt.running
		wpt.mu.RUnlock()

		if running != tc.expRun {
			t.Errorf("cmd=%s: expected running=%v, got %v", tc.cmd, tc.expRun, running)
		}
	}
}

func TestWPTFSControlLoopNonBlocking(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	wpt := &WPTFS{
		db:      db,
		stopCh:  make(chan struct{}),
		ctlPipe: make(chan string, 1),
	}

	go wpt.runControlLoop()
	time.Sleep(10 * time.Millisecond)

	select {
	case wpt.ctlPipe <- "start":
	default:
		t.Error("ctlPipe should be non-blocking")
	}

	close(wpt.stopCh)
	time.Sleep(10 * time.Millisecond)
}

func TestWPTFSStatusProgress(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	wpt := &WPTFS{
		db:         db,
		stopCh:     make(chan struct{}),
		ctlPipe:    make(chan string, 1),
		testIdx:    0,
		totalTests: 0,
		running:    false,
	}

	status := string(wpt.genStatus())
	if !strings.Contains(status, "progress: 0/0") {
		t.Error("status should contain progress: 0/0")
	}
}