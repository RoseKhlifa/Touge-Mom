package main

import (
	"os"
	"os/exec"
	"strconv"
)

// stayAwake keeps macOS from going to sleep when idle until the returned
// function is called, with caffeinate, which also stops when this program
// ends. Closing a laptop's lid still puts it to sleep.
func stayAwake(string) (func(), error) {
	cmd := exec.Command("/usr/bin/caffeinate", "-i", "-w", strconv.Itoa(os.Getpid()))
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}, nil
}
