//go:build !windows

package server

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

// setSysProcAttr puts the child into its own process group so that
// terminate can SIGTERM the entire tree via a negative PID.
func setSysProcAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// trackProcess is a no-op: the process group set by setSysProcAttr already
// holds everything the script starts.
func trackProcess(*exec.Cmd) {}

// terminate sends SIGTERM to the script's process group (set via Setpgid).
func terminate(pid int) {
	_ = syscall.Kill(-pid, syscall.SIGTERM)
}

// waitGroupExit waits until no process is left in the script's group: the shell
// dies on SIGTERM at once, while smelt and ffmpeg still remove partial output
// and record the job. Whatever is left after timeout is killed.
func waitGroupExit(pid int, timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for syscall.Kill(-pid, 0) == nil {
		if time.Now().After(deadline) {
			_ = syscall.Kill(-pid, syscall.SIGKILL)
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// scriptAlive reports whether pid is still the script for runID. The command
// line is checked because the PID may have been reused since it was recorded.
func scriptAlive(pid int, runID string) bool {
	args, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "cmdline"))
	if err != nil {
		if _, statErr := os.Stat("/proc/self/cmdline"); statErr == nil {
			return false
		}
		if args, err = exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "command=").Output(); err != nil {
			return false
		}
	}
	return bytes.Contains(args, []byte("smelt-"+runID+".sh"))
}
