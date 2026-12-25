package ffmpeg

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"golang.org/x/text/language"
)

// Dynamic-range kinds reported by ProbeRange.
const (
	RangeSDR   = "sdr"
	RangeHDR10 = "hdr10" // PQ transfer: HDR10 and HDR10+
	RangeHLG   = "hlg"
	RangeDV    = "dv" // Dolby Vision, whatever its base layer is
)

// Ranges lists the kinds ProbeRange can return.
var Ranges = []string{RangeSDR, RangeHDR10, RangeHLG, RangeDV}

// ProbeRange classifies the primary video stream's dynamic range.
func ProbeRange(ctx context.Context, path string) (string, error) {
	dv, err := ProbeDolbyVision(ctx, path)
	if err != nil {
		return "", err
	}
	if dv {
		return RangeDV, nil
	}
	h, err := ProbeHDR(ctx, path)
	switch {
	case err != nil:
		return "", err
	case h == nil:
		return RangeSDR, nil
	case h.IsPQ():
		return RangeHDR10, nil
	default:
		return RangeHLG, nil
	}
}

// bibliographic maps the ISO 639-2/B codes, which Matroska files commonly use,
// to the 639-3 form language.ParseBase produces for everything else.
var bibliographic = map[string]string{
	"alb": "sqi", "arm": "hye", "baq": "eus", "bur": "mya", "chi": "zho",
	"cze": "ces", "dut": "nld", "fre": "fra", "geo": "kat", "ger": "deu",
	"gre": "ell", "ice": "isl", "mac": "mkd", "mao": "mri", "may": "msa",
	"per": "fas", "rum": "ron", "slo": "slk", "tib": "bod", "wel": "cym",
}

// NormalizeLang turns a two- or three-letter language code into one canonical
// form, so that en, eng and en-US compare equal, as do ger, deu and de.
func NormalizeLang(code string) (string, error) {
	base, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(code)), "-")
	if t, ok := bibliographic[base]; ok {
		return t, nil
	}
	b, err := language.ParseBase(base)
	if err != nil {
		return "", fmt.Errorf("unknown language code %q", code)
	}
	return b.ISO3(), nil
}

// Tracks holds the normalized language of each audio and subtitle stream, in
// stream order. Untagged streams have an empty language.
type Tracks struct {
	Audio, Subs []string
}

// ProbeTracks reads the languages of path's audio and subtitle streams.
func ProbeTracks(ctx context.Context, path string) (*Tracks, error) {
	out, err := exec.CommandContext(ctx, "ffprobe",
		"-v", "error",
		"-show_entries", "stream=codec_type:stream_tags=language",
		"-of", "json",
		path,
	).Output()
	if err != nil {
		return nil, err
	}
	return parseTracks(out)
}

func parseTracks(data []byte) (*Tracks, error) {
	var doc struct {
		Streams []struct {
			Type string            `json:"codec_type"`
			Tags map[string]string `json:"tags"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse ffprobe track output: %w", err)
	}
	t := &Tracks{}
	for _, s := range doc.Streams {
		var lang string
		for k, v := range s.Tags {
			if strings.EqualFold(k, "language") {
				lang, _ = NormalizeLang(v)
			}
		}
		if lang == "und" {
			lang = ""
		}
		switch s.Type {
		case "audio":
			t.Audio = append(t.Audio, lang)
		case "subtitle":
			t.Subs = append(t.Subs, lang)
		}
	}
	return t, nil
}

// HasLang reports whether any track is tagged with the given language code.
func HasLang(tracks []string, code string) bool {
	want, err := NormalizeLang(code)
	if err != nil {
		return false
	}
	for _, l := range tracks {
		if l == want {
			return true
		}
	}
	return false
}

// SelectTracks returns the indexes of the tracks to keep for the wanted
// languages. Untagged tracks are kept, since they may be the wanted one;
// matched reports whether any track actually carried a wanted language.
func SelectTracks(tracks, langs []string) (keep []int, matched bool) {
	keep = []int{}
	for i, l := range tracks {
		if l == "" {
			keep = append(keep, i)
			continue
		}
		for _, want := range langs {
			if n, err := NormalizeLang(want); err == nil && n == l {
				keep, matched = append(keep, i), true
				break
			}
		}
	}
	return keep, matched
}

// trackMaps emits -map flags for one stream kind ("a" or "s") of an input.
// A nil selection maps every stream of that kind; an empty one maps none. The
// trailing "?" keeps a missing stream from failing the encode.
func trackMaps(input int, kind string, tracks []int) []string {
	in := strconv.Itoa(input) + ":" + kind
	if tracks == nil {
		return []string{"-map", in + "?"}
	}
	var args []string
	for _, i := range tracks {
		args = append(args, "-map", in+":"+strconv.Itoa(i)+"?")
	}
	return args
}
