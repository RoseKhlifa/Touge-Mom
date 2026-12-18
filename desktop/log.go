package main

import (
	"log"
	"os"
	"path/filepath"
	"sync"
)

// logLimit is the size past which the log starts over.
const logLimit = 4 << 20

// clientLog is the log, written to client.log in the data directory as well
// as stderr: a window has no console, and a short history helps with a
// problem report. The file stays open until the program ends, so an error on
// the way out is recorded too.
type clientLog struct {
	mu   sync.Mutex
	name string
	file *os.File
}

// openLog sends the log to client.log in dir, and returns it; the log goes
// to stderr alone if the file cannot be opened. It only appends: a second
// launch, which quits as soon as it finds the program running, opens the
// log too, and must not move the file the running copy writes to.
func openLog(dir string) (*clientLog, error) {
	l := &clientLog{name: filepath.Join(dir, "client.log")}
	log.SetOutput(l)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return l, err
	}
	file, err := os.OpenFile(l.name, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return l, err
	}
	l.file = file
	return l, nil
}

// Write writes to the file and to stderr, as far as each one takes it: a
// windowed program on Windows has no usable stderr.
func (l *clientLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		_, _ = l.file.Write(p)
	}
	_, _ = os.Stderr.Write(p)
	return len(p), nil
}

// trim starts the log over once it passes logLimit, keeping the earlier one
// as client.log.1. Call it only from the copy of the program that holds the
// single-instance lock, the only one that goes on writing.
func (l *clientLog) trim() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return
	}
	if info, err := l.file.Stat(); err != nil || info.Size() <= logLimit {
		return
	}
	// The file is closed first: Windows does not move an open file.
	_ = l.file.Close()
	_ = os.Rename(l.name, l.name+".1")
	file, err := os.OpenFile(l.name, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		l.file = nil
		return
	}
	l.file = file
}
