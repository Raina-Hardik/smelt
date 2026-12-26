//go:build !windows

package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// fakeTools puts stub ffmpeg/ffprobe on PATH: ffprobe prints probeOut, ffmpeg
// leaves a marker file whenever it is run.
func fakeTools(t *testing.T, probeOut string) (ran func() bool) {
	t.Helper()
	dir := t.TempDir()
	marker := filepath.Join(dir, "ffmpeg-ran")
	for name, body := range map[string]string{
		"ffprobe": "#!/bin/sh\necho '" + probeOut + "'\n",
		"ffmpeg":  "#!/bin/sh\n: > '" + marker + "'\nexit 1\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	return func() bool { _, err := os.Stat(marker); return err == nil }
}

func doCmdForTest(t *testing.T, set map[string]any) *cobra.Command {
	t.Helper()
	t.Cleanup(viper.Reset)
	for k, v := range map[string]any{
		"smelt.db": "", "transcode.codec": "h265", "transcode.crf": 23,
		"transcode.preset": "medium", "transcode.hwaccel": "none",
	} {
		viper.Set(k, v)
	}
	for k, v := range set {
		viper.Set(k, v)
	}
	c := &cobra.Command{}
	c.SetContext(t.Context())
	return c
}

func TestDoTranscodeBlocksDolbyVision(t *testing.T) {
	for _, tc := range []struct {
		name  string
		allow bool
	}{{"blocked by default", false}, {"allowed when acknowledged", true}} {
		t.Run(tc.name, func(t *testing.T) {
			ran := fakeTools(t, `{"streams":[{"codec_type":"video","side_data_list":[{"side_data_type":"DOVI configuration record"}]}]}`)
			src := filepath.Join(t.TempDir(), "dv.mkv")
			if err := os.WriteFile(src, []byte("original"), 0o600); err != nil {
				t.Fatal(err)
			}
			c := doCmdForTest(t, map[string]any{"transcode.inplace": true, "transcode.allow_hdr_loss": tc.allow})
			err := doTranscode(c, src)
			if ran() != tc.allow {
				t.Errorf("ffmpeg ran = %v, want %v", ran(), tc.allow)
			}
			if !tc.allow && err != nil {
				t.Errorf("doTranscode = %v, want nil for a blocked file", err)
			}
			if b, _ := os.ReadFile(src); string(b) != "original" {
				t.Errorf("source changed to %q", b)
			}
		})
	}
}

func TestDoTranscodeSkipsExistingOutput(t *testing.T) {
	ran := fakeTools(t, "{}")
	dir := t.TempDir()
	src := filepath.Join(dir, "a.mkv")
	for _, p := range []string{src, filepath.Join(dir, "a.smelt.mkv")} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := doTranscode(doCmdForTest(t, map[string]any{"transcode.suffix": ".smelt"}), src); err != nil {
		t.Fatal(err)
	}
	if ran() {
		t.Error("ffmpeg ran although the output already exists")
	}
}

func TestDoTranscodeKeepsHardlinks(t *testing.T) {
	for _, skip := range []bool{true, false} {
		ran := fakeTools(t, `{"streams":[{"codec_type":"video","codec_name":"h264"}]}`)
		dir := t.TempDir()
		src := filepath.Join(dir, "a.mkv")
		if err := os.WriteFile(src, []byte("original"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Link(src, filepath.Join(dir, "b.mkv")); err != nil {
			t.Skip(err)
		}
		c := doCmdForTest(t, map[string]any{"transcode.inplace": true, "transcode.skip_hardlinked": skip})
		if err := doTranscode(c, src); skip && err != nil {
			t.Errorf("doTranscode = %v, want nil for a skipped file", err)
		}
		if ran() == skip {
			t.Errorf("skip_hardlinked=%v: ffmpeg ran = %v", skip, ran())
		}
	}
}
