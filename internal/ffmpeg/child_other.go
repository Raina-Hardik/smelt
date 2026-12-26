//go:build !linux

package ffmpeg

import "os/exec"

func dieWithParent(*exec.Cmd) {}
