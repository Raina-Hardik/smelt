//go:build windows

package server

import (
	"os/exec"
	"strconv"
	"time"
)

// setSysProcAttr is a no-op on Windows; process groups work differently and
// smelt serve is primarily a Linux/macOS server process.
func setSysProcAttr(_ *exec.Cmd) {}

// terminate kills the script and everything it started: Windows has no SIGTERM
// to send to a process group, and killing only the shell would leave smelt and
// ffmpeg running. Their partial output is left for 'smelt clean'.
func terminate(pid int) {
	_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid)).Run()
}

func waitGroupExit(int, time.Duration) {}

// scriptAlive always reports false: a run cannot be re-attached on Windows.
func scriptAlive(int, string) bool { return false }
