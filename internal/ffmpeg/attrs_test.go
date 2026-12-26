package ffmpeg

import "testing"

func TestBitDepthFromPixFmt(t *testing.T) {
	cases := map[string]int{
		"":            0,
		"yuv420p":     8,
		"yuvj420p":    8,
		"nv12":        8,
		"yuv420p10le": 10,
		"p010le":      10,
		"yuv422p10le": 10,
		"yuv420p12le": 12,
		"p016le":      16,
		"gray16be":    16,
		"yuv444p":     8,
	}
	for pf, want := range cases {
		if got := bitDepthFromPixFmt(pf); got != want {
			t.Errorf("bitDepthFromPixFmt(%q) = %d, want %d", pf, got, want)
		}
	}
}

func TestHWPipelineBitDepth(t *testing.T) {
	cases := map[string]int{
		"yuv420p":     8,
		"yuvj420p":    8,
		"nv12":        8,
		"nv21":        8,
		"yuv420p10le": 10,
		"p010le":      10,
		"yuv422p10le": 0, // 4:2:2 → software pipeline
		"yuv444p":     0, // 4:4:4 → software pipeline
		"yuv420p12le": 0, // 12-bit → software pipeline
		"":            0,
	}
	for pf, want := range cases {
		if got := HWPipelineBitDepth(pf); got != want {
			t.Errorf("HWPipelineBitDepth(%q) = %d, want %d", pf, got, want)
		}
	}
}
