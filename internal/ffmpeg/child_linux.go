package ffmpeg

import (
	"os/exec"
	"syscall"
)

// dieWithParent makes the kernel kill ffmpeg if smelt itself is killed. A paced
// ffmpeg could otherwise be left suspended for good.
func dieWithParent(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
}
