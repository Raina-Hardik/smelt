//go:build !linux && !darwin && !windows

package ffmpeg

// hwPriority is empty on the BSDs and other systems: --hwaccel=auto encodes in
// software there, and an explicit --hwaccel is still probed before use.
var hwPriority []string

// vaapiDevice is a no-op here; VAAPI device selection is only implemented on Linux.
func vaapiDevice() string { return "" }
