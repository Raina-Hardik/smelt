package workflow

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Raina-Hardik/smelt/internal/ffmpeg"
)

func TestParseSize(t *testing.T) {
	for in, want := range map[string]int64{"0": 0, "1024": 1024, "700MB": 700e6, "5gb": 5e9, "1.5GiB": 3 << 29, "12B": 12} {
		if got, err := ParseSize(in); err != nil || got != want {
			t.Errorf("ParseSize(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "GB", "-1GB", "5 GB", "big", "NaN", "Inf", "1e30TB"} {
		if got, err := ParseSize(bad); err == nil {
			t.Errorf("ParseSize(%q) = %d, want an error", bad, got)
		}
	}
}

func TestRuleValueValidation(t *testing.T) {
	for _, ok := range []string{
		"when size gt 5GB do skip", "when hdr ne sdr do skip", "when depth eq 10 do skip",
		"when audio-lang eq jpn and sub-lang ne en do transcode --audio-lang eng,jpn",
	} {
		r, err := ParseRule(ok)
		if err != nil {
			t.Errorf("%s: %v", ok, err)
			continue
		}
		if err := ValidateProgramInput("n", "", "/src", []string{"mkv"}, []Rule{r}); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"when size gt big do skip", "when size eq 5GB do skip", "when hdr eq yes do skip",
		"when audio-lang eq english do skip", "when height gt tall do skip", "when duration gt long do skip",
	} {
		if _, err := ParseRule(bad); err == nil {
			t.Errorf("%s: should be rejected", bad)
		}
	}
}

func fakeFile(t *testing.T, a ffmpeg.FileAttrs) *File {
	t.Helper()
	path := filepath.Join(t.TempDir(), "a.MKV")
	if err := os.WriteFile(path, make([]byte, 2000), 0o600); err != nil {
		t.Fatal(err)
	}
	return &File{
		path:   path,
		attrs:  func() (*ffmpeg.FileAttrs, error) { return &a, nil },
		hdr:    func() (string, error) { return "hdr10", nil },
		tracks: func() (*ffmpeg.Tracks, error) { return &ffmpeg.Tracks{Audio: []string{"jpn", ""}}, nil },
	}
}

func TestEveryConditionMatches(t *testing.T) {
	f := fakeFile(t, ffmpeg.FileAttrs{VideoCodec: "h264", AudioCodec: "aac", Height: 1080, Width: 1920, BitRate: 5000, DurationS: 60, BitDepth: 10})
	cases := map[string][2]string{ // a value that matches, and one that does not
		"codec-eq": {"h264", "hevc"}, "codec-ne": {"hevc", "h264"},
		"audio-eq": {"aac", "opus"}, "audio-ne": {"opus", "aac"},
		"ext-eq": {"mkv", "mp4"}, "ext-ne": {"mp4", "MKV"},
		"height-gt": {"1079", "1080"}, "height-lt": {"1081", "1080"}, "height-ge": {"1080", "1081"}, "height-le": {"1080", "1079"},
		"width-gt": {"1919", "1920"}, "width-lt": {"1921", "1920"},
		"bitrate-gt": {"4999", "5000"}, "bitrate-lt": {"5001", "5000"},
		"duration-gt": {"59.9", "60"}, "duration-lt": {"60.1", "60"},
		"size-gt": {"1KB", "2KB"}, "size-lt": {"3KB", "2KB"},
		"depth-eq": {"10", "8"}, "depth-gt": {"8", "10"}, "depth-lt": {"12", "10"},
		"hdr-eq": {"hdr10", "sdr"}, "hdr-ne": {"sdr", "hdr10"},
		"audio-lang-eq": {"ja", "eng"}, "audio-lang-ne": {"eng", "jpn"},
		"sub-lang-eq": {"", "eng"}, "sub-lang-ne": {"eng", ""},
	}
	for _, field := range Fields {
		for _, op := range field.Ops {
			name := field.Name + "-" + op.Name
			values, ok := cases[name]
			if !ok {
				t.Errorf("%s has no test case", name)
				continue
			}
			for i, v := range values {
				if v == "" {
					continue
				}
				got, err := Cond{field.Name, op.Name, v}.Match(f)
				if err != nil || got != (i == 0) {
					t.Errorf("%s %s = %v, %v; want %v", name, v, got, err, i == 0)
				}
			}
		}
	}
}

func TestUnknownValuesDoNotMatch(t *testing.T) {
	f := fakeFile(t, ffmpeg.FileAttrs{})
	if ok, _ := (Cond{"depth", "lt", "10"}).Match(f); ok {
		t.Error("an unknown bit depth matched")
	}
	f.attrs = func() (*ffmpeg.FileAttrs, error) { return nil, errors.New("unreadable") }
	for _, op := range []string{"eq", "ne"} {
		if ok, err := (Cond{"codec", op, "hevc"}).Match(f); ok || err == nil {
			t.Errorf("codec %s on an unreadable file = %v, %v", op, ok, err)
		}
	}
	if _, err := (Cond{"codec", "gt", "1"}).Match(f); err == nil {
		t.Error("codec gt was accepted")
	}
}
