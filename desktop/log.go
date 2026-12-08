package main

import (
	"io"
	"log"
	"os"
	"path/filepath"
)

// openLog also writes the log to client.log in the data directory: a window
// has no console, and a short history helps with a problem report. The file
// starts over once it passes 4 MB and stays open until the program ends, so
// an error on the way out is recorded too. The returned writer is the log's
// destination, stderr alone if the file cannot be opened.
func openLog(dir string) (io.Writer, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return os.Stderr, err
	}
	name := filepath.Join(dir, "client.log")
	if info, err := os.Stat(name); err == nil && info.Size() > 4<<20 {
		_ = os.Rename(name, name+".1")
	}
	file, err := os.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return os.Stderr, err
	}
	out := everyWriter{file, os.Stderr}
	log.SetOutput(out)
	return out, nil
}

// everyWriter writes to each writer whatever the others do: a windowed
// program on Windows has no usable stderr.
type everyWriter []io.Writer

func (writers everyWriter) Write(p []byte) (int, error) {
	for _, w := range writers {
		_, _ = w.Write(p)
	}
	return len(p), nil
}
