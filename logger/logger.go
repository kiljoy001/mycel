package log

import (
	"fmt"
	"io"
	"log"
	"os"
	"sync"
	"time"
)

var (
	mu      sync.Mutex
	quiet   bool
	Debug   bool
	logFile *os.File
)

// SetLogFile opens a file for logging. All log output is also written directly to this file.
func SetLogFile(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return err
	}
	logFile = f
	w := io.MultiWriter(os.Stderr, f)
	log.SetOutput(w)
	return nil
}

func writeToFile(format string, v ...interface{}) {
	if logFile != nil {
		msg := fmt.Sprintf(format, v...)
		fmt.Fprintf(logFile, "%s %s\n", time.Now().Format("2006/01/02 15:04:05"), msg)
		logFile.Sync()
	}
}

func SetQuiet() {
	mu.Lock()
	defer mu.Unlock()

	quiet = true
}

func Printf(format string, v ...interface{}) {
	if Debug && !quiet {
		log.Printf(format, v...)
	}
	writeToFile(format, v...)
}

func Infof(format string, v ...interface{}) {
	if !quiet {
		log.Printf(format, v...)
	}
	writeToFile(format, v...)
}

func Errorf(format string, v ...interface{}) {
	if !quiet {
		log.Printf(format, v...)
	}
	writeToFile(format, v...)
}

func Fatalf(format string, v ...interface{}) {
	writeToFile("FATAL: "+format, v...)
	log.Fatalf(format, v...)
}
