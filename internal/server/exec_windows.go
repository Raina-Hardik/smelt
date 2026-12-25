//go:build windows

package server

import (
	"os"
	"os/exec"
	"time"
)

// setSysProcAttr is a no-op on Windows; process groups work differently and
// smelt serve is primarily a Linux/macOS server process.
func setSysProcAttr(_ *exec.Cmd) {}

// terminate kills the tracked process directly: Windows has no SIGTERM to send
// to a process group.
func terminate(pid int) {
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
	}
}

func waitGroupExit(int, time.Duration) {}

// scriptAlive always reports false: a run cannot be re-attached on Windows.
func scriptAlive(int, string) bool { return false }
