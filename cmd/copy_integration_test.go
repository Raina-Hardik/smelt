//go:build integration

package cmd

import (
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Raina-Hardik/smelt/internal/config"
	"github.com/Raina-Hardik/smelt/internal/ffmpeg"
	"github.com/Raina-Hardik/smelt/internal/scanner"
	"github.com/Raina-Hardik/smelt/internal/worker"
)

func videoHash(t *testing.T, path string) string {
	t.Helper()
	out, err := exec.Command("ffmpeg", "-v", "error", "-i", path, "-map", "0:v:0", "-c", "copy", "-f", "streamhash", "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestVideoCopyRemovesTracksOnly(t *testing.T) {
	src := multiLang(t, "a.mkv", "-c:v", "libx265", "-x265-params", "log-level=error")
	before := videoHash(t, src)
	cfg := config.Defaults()
	cfg.Codec, cfg.InPlace = "copy", true
	plan := func() []scanner.MediaFile {
		files, err := scanner.Scan(filepath.Dir(src), []string{"mkv"})
		if err != nil {
			t.Fatal(err)
		}
		todo, _, _ := worker.Plan(t.Context(), files, cfg, nil)
		return todo
	}

	if n := len(plan()); n != 0 {
		t.Errorf("nothing asked for: planned %d, want 0", n)
	}
	cfg.AudioLangs = []string{"kor"}
	if n := len(plan()); n != 0 {
		t.Errorf("no audio matches, so all is kept: planned %d, want 0", n)
	}

	cfg.AudioLangs, cfg.SubLangs = []string{"eng"}, []string{"eng"}
	todo := plan()
	if len(todo) != 1 {
		t.Fatalf("planned %d, want 1", len(todo))
	}
	if err := worker.New(cfg, nil).Run(t.Context(), todo); err != nil {
		t.Fatal(err)
	}
	got, err := ffmpeg.ProbeTracks(t.Context(), src)
	if err != nil {
		t.Fatal(err)
	}
	if want := (ffmpeg.Tracks{Audio: []string{"eng", ""}, Subs: []string{"eng"}}); !reflect.DeepEqual(*got, want) {
		t.Errorf("tracks = %+v, want %+v", *got, want)
	}
	if videoHash(t, src) != before {
		t.Error("the video stream changed")
	}
	if n := len(plan()); n != 0 {
		t.Errorf("second pass planned %d, want 0", n)
	}

	cfg.AudioCodec = "opus"
	todo = plan()
	if len(todo) != 1 {
		t.Fatalf("audio conversion: planned %d, want 1", len(todo))
	}
	if err := worker.New(cfg, nil).Run(t.Context(), todo); err != nil {
		t.Fatal(err)
	}
	if videoHash(t, src) != before {
		t.Error("the video stream changed with the audio")
	}
	if n := len(plan()); n != 0 {
		t.Errorf("after audio conversion planned %d, want 0", n)
	}
}
