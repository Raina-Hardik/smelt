package workflow

import (
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/Raina-Hardik/smelt/internal/config"
)

func baseCfg() *config.Config {
	return &config.Config{
		Src: "/mnt/media", Ext: []string{"mkv", "mp4"}, Codec: "h265", CRF: 23,
		Preset: "medium", HWAccel: "auto", Workers: 8, Suffix: ".smelt", AudioCodec: "copy",
	}
}

func TestScriptCoreShape(t *testing.T) {
	s := Script(baseCfg(), Options{Name: "nightly", Binary: "/usr/bin/smelt", Now: time.Unix(0, 0).UTC()})
	wants := []string{
		"#!/bin/sh",
		"# smelt workflow: nightly",
		"set -eu",
		"flock -n 9",                 // overlap guard
		"'/usr/bin/smelt' transcode", // quoted binary
		"--src '/mnt/media'",
		"--ext 'mkv,mp4'",
		"--codec 'h265'",
		"--crf '23'",
		"--audio-codec 'copy'",
	}
	for _, w := range wants {
		if !strings.Contains(s, w) {
			t.Errorf("script missing %q\n---\n%s", w, s)
		}
	}
}

func TestScriptConditionalFlags(t *testing.T) {
	cfg := baseCfg()
	cfg.InPlace = true
	cfg.SkipHardlinked = true
	cfg.Force = true
	cfg.MaxHeight = 1080
	cfg.OnlyIfSmaller = true
	cfg.Container = "mp4"
	cfg.OutputDir = "" // inplace + output-dir are mutually exclusive; leave unset
	cfg.AudioBitrate = "192k"
	cfg.ExtraArgs = []string{"-vf", "scale=1280:-2"}

	s := Script(cfg, Options{})
	for _, w := range []string{
		"--max-height '1080'", "--only-if-smaller",
		"--inplace", "--skip-hardlinked", "--force", "--to 'mp4'",
		"--audio-bitrate '192k'", "--ffmpeg-arg '-vf'", "--ffmpeg-arg 'scale=1280:-2'",
		"--assume-yes", // inplace must run non-interactively
	} {
		if !strings.Contains(s, w) {
			t.Errorf("script missing %q", w)
		}
	}

	// A non-inplace script must not silently assume-yes.
	if strings.Contains(Script(baseCfg(), Options{}), "--assume-yes") {
		t.Error("non-inplace workflow should not include --assume-yes")
	}
}

func TestScriptChunkFlags(t *testing.T) {
	if s := Script(baseCfg(), Options{}); strings.Contains(s, "--chunk") {
		t.Error("chunk flags must be omitted when chunking is off")
	}
	cfg := baseCfg()
	cfg.ChunkDuration = 10 * time.Minute
	cfg.ChunkCooldown = 30 * time.Second
	cfg.MaxTemp = "auto"
	s := Script(cfg, Options{})
	for _, w := range []string{"--chunk-duration '10m0s'", "--chunk-cooldown '30s'", "--max-temp 'auto'"} {
		if !strings.Contains(s, w) {
			t.Errorf("script missing %q", w)
		}
	}
}

func TestShellQuoteEscapes(t *testing.T) {
	cases := map[string]string{
		"plain":      "'plain'",
		"a b":        "'a b'",
		"it's":       `'it'\''s'`,
		"/mnt/x y/z": "'/mnt/x y/z'",
	}
	for in, want := range cases {
		if got := shellQuote(in); got != want {
			t.Errorf("shellQuote(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCrontabLine(t *testing.T) {
	got := CrontabLine("/opt/wf/nightly.sh", "0 3 * * *")
	want := "0 3 * * * '/opt/wf/nightly.sh' >> '/opt/wf/nightly.sh.log' 2>&1"
	if got != want {
		t.Errorf("CrontabLine = %q, want %q", got, want)
	}
}

func TestSanitize(t *testing.T) {
	if got := sanitize("my media/run #1"); got != "my-media-run--1" {
		t.Errorf("sanitize = %q", got)
	}
}

func TestScriptAndCrontabQuoteEverything(t *testing.T) {
	name := `Bob"s 'job' $(id)`
	script := Script(baseCfg(), Options{Name: name})
	cmd := exec.Command("sh", "-n")
	cmd.Stdin = strings.NewReader(script)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("sh -n: %v\n%s", err, out)
	}
	if want := shellQuote("smelt workflow " + name + ": already running"); !strings.Contains(script, want) {
		t.Errorf("the name is not quoted:\n%s", script)
	}
	got := CrontabLine("/tmp/my 100% job.sh", "0 3 * * *")
	if want := `0 3 * * * '/tmp/my 100\% job.sh' >> '/tmp/my 100\% job.sh.log' 2>&1`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestParseRuleRejectsUnknownActions(t *testing.T) {
	for _, line := range []string{"do transcde --codec h265", "when codec ne hevc do copy"} {
		if _, err := ParseRule(line); err == nil || !strings.Contains(err.Error(), "valid: transcode, check, skip") {
			t.Errorf("ParseRule(%q) = %v", line, err)
		}
	}
}
