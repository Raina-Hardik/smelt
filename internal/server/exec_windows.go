//go:build windows

package server

import (
	"os/exec"
	"strconv"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// jobs maps a script's PID to the job object holding it and everything it
// starts. A job is Windows' process group: children join it automatically,
// even through Git for Windows' sh.exe launcher, whose MSYS processes don't
// form a tree taskkill /T can follow.
var jobs sync.Map

// setSysProcAttr is a no-op on Windows; trackProcess does the grouping.
func setSysProcAttr(_ *exec.Cmd) {}

// trackProcess puts a started script into its own job object. Anything the
// script started before this ran escapes the job, but sh has not started
// anything that early.
func trackProcess(cmd *exec.Cmd) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return
	}
	proc, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		_ = windows.CloseHandle(job)
		return
	}
	defer func() { _ = windows.CloseHandle(proc) }()
	if err := windows.AssignProcessToJobObject(job, proc); err != nil {
		_ = windows.CloseHandle(job)
		return
	}
	jobs.Store(cmd.Process.Pid, job)
}

// terminate kills the script and everything it started: Windows has no SIGTERM,
// so smelt and ffmpeg get no chance to clean up and their partial output is
// left for 'smelt clean'.
func terminate(pid int) {
	if job, ok := jobs.Load(pid); ok {
		_ = windows.TerminateJobObject(job.(windows.Handle), 1)
		return
	}
	_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid)).Run()
}

// waitGroupExit waits until no process is left in the script's job, killing
// whatever is left after timeout, then releases the job.
func waitGroupExit(pid int, timeout time.Duration) {
	v, ok := jobs.LoadAndDelete(pid)
	if !ok {
		return
	}
	job := v.(windows.Handle)
	defer func() { _ = windows.CloseHandle(job) }()
	if !waitEmpty(job, timeout) {
		_ = windows.TerminateJobObject(job, 1)
		waitEmpty(job, timeout)
	}
}

func waitEmpty(job windows.Handle, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for activeProcesses(job) > 0 {
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
	return true
}

// jobAccounting is JOBOBJECT_BASIC_ACCOUNTING_INFORMATION, which x/sys/windows
// does not define.
type jobAccounting struct {
	TotalUserTime             int64
	TotalKernelTime           int64
	ThisPeriodTotalUserTime   int64
	ThisPeriodTotalKernelTime int64
	TotalPageFaultCount       uint32
	TotalProcesses            uint32
	ActiveProcesses           uint32
	TotalTerminatedProcesses  uint32
}

func activeProcesses(job windows.Handle) uint32 {
	var info jobAccounting
	err := windows.QueryInformationJobObject(job, windows.JobObjectBasicAccountingInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil)
	if err != nil {
		return 0
	}
	return info.ActiveProcesses
}

// scriptAlive always reports false: a run cannot be re-attached on Windows.
func scriptAlive(int, string) bool { return false }
