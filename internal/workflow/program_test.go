package workflow

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Raina-Hardik/smelt/internal/config"
)

func TestRuleJSONTagsAreLowercase(t *testing.T) {
	r := Rule{
		When: []Cond{{Field: "codec", Op: "ne", Value: "hevc"}},
		Do:   Action{Cmd: "transcode", Args: []string{"--codec", "h265"}},
	}
	out, err := json.Marshal(r)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	got := string(out)
	want := `{"when":[{"field":"codec","op":"ne","value":"hevc"}],"do":{"cmd":"transcode","args":["--codec","h265"]}}`
	if got != want {
		t.Errorf("Rule JSON shape mismatch (server API contract):\n got:  %s\n want: %s", got, want)
	}
}

var testOpts = Options{
	Binary:  "/usr/bin/smelt",
	Version: "v0.11.0",
	Now:     time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC),
}

func TestRenderContainsManifestBlock(t *testing.T) {
	p := Program{
		Name: "nightly",
		Src:  "/mnt/media",
		Ext:  []string{"mkv", "mp4"},
		Rules: []Rule{
			{
				When: []Cond{{Field: "codec", Op: "ne", Value: "hevc"}},
				Do:   Action{Cmd: "transcode", Args: []string{"--codec", "h265", "--crf", "23"}},
			},
		},
	}

	out := Render(p, testOpts)

	if !strings.Contains(out, "# >>> smelt:manifest v1 >>>") {
		t.Error("missing manifest open marker")
	}
	if !strings.Contains(out, "# <<< smelt:manifest <<<") {
		t.Error("missing manifest close marker")
	}
	if !strings.Contains(out, "# src: /mnt/media") {
		t.Error("manifest missing src")
	}
	if !strings.Contains(out, "# rule: when codec ne hevc") {
		t.Error("manifest missing rule")
	}
	if !strings.Contains(out, "flock") {
		t.Error("missing flock overlap guard")
	}
	if !strings.Contains(out, "gum") {
		t.Error("missing gum affordance block")
	}
}

func TestRenderEmitsRunLifecycle(t *testing.T) {
	p := Program{
		Name: "nightly",
		Src:  "/mnt/media",
		Ext:  []string{"mkv"},
		Rules: []Rule{
			{When: []Cond{{Field: "codec", Op: "ne", Value: "hevc"}}, Do: Action{Cmd: "transcode", Args: []string{"--codec", "h265"}}},
		},
	}
	out := Render(p, testOpts)

	if !strings.Contains(out, `RUN_ID="${SMELT_RUN_ID:-$(date +%s)-$$}"`) {
		t.Error("missing RUN_ID auto-generation")
	}
	if !strings.Contains(out, "each --src '/mnt/media'") || !strings.Contains(out, `--run-id "$RUN_ID"`) {
		t.Error("each invocation missing --run-id")
	}
	if !strings.Contains(out, `finish-run --run-id "$RUN_ID"`) {
		t.Error("missing finish-run line")
	}
	if !strings.Contains(out, "|| true") {
		t.Error("do branch missing '|| true' resilience guard")
	}
}

func TestRenderThreadsDBFlag(t *testing.T) {
	p := Program{
		Name: "nightly",
		Src:  "/mnt/media",
		Ext:  []string{"mkv"},
		Rules: []Rule{
			{When: []Cond{{Field: "codec", Op: "ne", Value: "hevc"}}, Do: Action{Cmd: "transcode", Args: []string{"--codec", "h265"}}},
		},
	}

	opts := testOpts
	opts.DBPath = "/data/history.db"
	out := Render(p, opts)

	if !strings.Contains(out, "each --src '/mnt/media' --ext 'mkv' --name 'nightly' --run-id \"$RUN_ID\" --db '/data/history.db'") {
		t.Error("each invocation missing threaded --db flag")
	}
	if !strings.Contains(out, "--run-id \"$RUN_ID\" -y --db '/data/history.db' || true") {
		t.Error("do invocation missing threaded --db flag")
	}
	if !strings.Contains(out, "finish-run --run-id \"$RUN_ID\" --db '/data/history.db'") {
		t.Error("finish-run invocation missing threaded --db flag")
	}

	// An empty path disables the history, so it has to be passed on too.
	if !strings.Contains(Render(p, testOpts), "finish-run --run-id \"$RUN_ID\" --db ''") {
		t.Error("an empty --db was not passed on")
	}
}

func TestRuleRoundTrip(t *testing.T) {
	for _, line := range []string{
		"when codec ne hevc and height gt 1080 do transcode --codec h265 --crf 24",
		"do skip",
	} {
		r, err := ParseRule(line)
		if err != nil {
			t.Fatal(err)
		}
		if got := renderRuleLine(r); got != line {
			t.Errorf("round trip of %q = %q", line, got)
		}
		if out := Render(Program{Src: "/m", Rules: []Rule{r}}, testOpts); !strings.Contains(out, "# rule: "+line+"\n") {
			t.Errorf("the script does not describe rule %q", line)
		}
	}
}

func TestParseRuleValid(t *testing.T) {
	cases := []struct {
		line   string
		fields int
		cmd    string
	}{
		{"when codec ne hevc do transcode --codec h265 --crf 23", 1, "transcode"},
		{"when codec ne hevc and height gt 1080 do transcode --codec h265 --crf 24", 2, "transcode"},
		{"do skip", 0, "skip"},
		{"do check", 0, "check"},
	}
	for _, c := range cases {
		r, err := ParseRule(c.line)
		if err != nil {
			t.Errorf("ParseRule(%q): %v", c.line, err)
			continue
		}
		if len(r.When) != c.fields {
			t.Errorf("ParseRule(%q): got %d conditions, want %d", c.line, len(r.When), c.fields)
		}
		if r.Do.Cmd != c.cmd {
			t.Errorf("ParseRule(%q): cmd = %q, want %q", c.line, r.Do.Cmd, c.cmd)
		}
	}
}

func TestParseRuleInvalid(t *testing.T) {
	bad := []string{
		"when codec ne do transcode",         // condition missing value
		"when codec ne hevc transcode",       // missing 'do'
		"",                                   // empty
		"do",                                 // missing action
		"when width le 1920 do transcode",    // le not valid for width
		"when height eq 1080 do transcode",   // eq not valid for height
		"when codec gt hevc do transcode",    // gt not valid for codec
		"when nosuchfield eq 1 do transcode", // unknown field
	}
	for _, line := range bad {
		if _, err := ParseRule(line); err == nil {
			t.Errorf("ParseRule(%q) should have errored", line)
		}
	}
}

func TestValidateFieldOp(t *testing.T) {
	valid := []struct{ field, op string }{
		{"codec", "eq"}, {"codec", "ne"},
		{"audio", "eq"}, {"audio", "ne"},
		{"ext", "eq"}, {"ext", "ne"},
		{"height", "gt"}, {"height", "lt"}, {"height", "ge"}, {"height", "le"},
		{"width", "gt"}, {"width", "lt"},
		{"bitrate", "gt"}, {"bitrate", "lt"},
		{"duration", "gt"}, {"duration", "lt"},
	}
	for _, c := range valid {
		if err := validateFieldOp(c.field, c.op); err != nil {
			t.Errorf("validateFieldOp(%q, %q) = %v, want nil", c.field, c.op, err)
		}
	}
}

func TestScriptBackwardCompat(t *testing.T) {
	cfg := config.Defaults()
	cfg.Src = "/mnt/media"
	cfg.Ext = []string{"mkv", "mp4"}
	cfg.Codec = "h265"
	cfg.CRF = 23

	// Script() must still produce a valid shell script with the transcode call.
	out := Script(cfg, testOpts)
	if !strings.Contains(out, "smelt transcode") && !strings.Contains(out, "transcode") {
		t.Error("Script() output missing transcode call")
	}
	// Must NOT contain the program manifest block (Script uses the old single-call format).
	if strings.Contains(out, "smelt:manifest") {
		t.Error("Script() should not emit a smelt:manifest block")
	}
}

func TestTranscodeArgsExported(t *testing.T) {
	cfg := config.Defaults()
	cfg.Src = "/mnt/media"
	cfg.Codec = "h265"
	cfg.CRF = 20

	args := TranscodeArgs(cfg)
	if len(args) == 0 {
		t.Error("TranscodeArgs returned empty slice")
	}
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "--codec") {
		t.Error("TranscodeArgs missing --codec flag")
	}
	if !strings.Contains(joined, "--crf") {
		t.Error("TranscodeArgs missing --crf flag")
	}
	if !strings.Contains(joined, "--db "+shellQuote(cfg.DBPath)) {
		t.Error("TranscodeArgs missing threaded --db flag (subprocess would fall back to the default DB path)")
	}
}

func TestTranscodeArgsForwardsHWDecodeOff(t *testing.T) {
	cfg := config.Defaults()
	cfg.Src = "/mnt/media"

	if joined := strings.Join(TranscodeArgs(cfg), " "); strings.Contains(joined, "--hwdecode") {
		t.Errorf("default (auto) must not render --hwdecode: %s", joined)
	}
	cfg.HWDecode = "off"
	if joined := strings.Join(TranscodeArgs(cfg), " "); !strings.Contains(joined, "--hwdecode 'off'") {
		t.Errorf("hwdecode off must render into the script: %s", joined)
	}
}
