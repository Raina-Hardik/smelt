package workflow

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/Raina-Hardik/smelt/internal/ffmpeg"
)

var sizeUnits = []struct {
	suffix string
	mult   float64
}{
	{"KiB", 1 << 10}, {"MiB", 1 << 20}, {"GiB", 1 << 30}, {"TiB", 1 << 40},
	{"KB", 1e3}, {"MB", 1e6}, {"GB", 1e9}, {"TB", 1e12}, {"B", 1},
}

// ParseSize parses a file size such as 700MB, 1.5GiB or a plain byte count.
func ParseSize(s string) (int64, error) {
	num, mult := s, 1.0
	for _, u := range sizeUnits {
		if len(s) > len(u.suffix) && strings.EqualFold(s[len(s)-len(u.suffix):], u.suffix) {
			num, mult = s[:len(s)-len(u.suffix)], u.mult
			break
		}
	}
	n, err := strconv.ParseFloat(num, 64)
	if err != nil || n < 0 || n*mult >= math.MaxInt64 || math.IsNaN(n) {
		return 0, fmt.Errorf("invalid size %q (use e.g. 700MB, 5GB or 1.5GiB)", s)
	}
	return int64(n * mult), nil
}

// An Op is one comparison a Field supports; Usage is the help text of its flag.
type Op struct{ Name, Usage string }

// A Field is something about a file that a rule can test. Fields is the only
// list of them: rule validation, the flags of `smelt match` and the comparison
// itself all come from it.
type Field struct {
	Name  string
	Type  string // what kind of value it takes, as shown in help
	Ops   []Op
	check func(value string) error
	match func(f *File, op, value string) (bool, error)
}

var Fields = []Field{
	{"codec", "string", []Op{
		{"eq", "video codec is `CODEC`, e.g. h264, hevc, av1, vp9"},
		{"ne", "video codec is not `CODEC`"},
	}, nil, attrText(func(a *ffmpeg.FileAttrs) string { return a.VideoCodec })},
	{"audio", "string", []Op{
		{"eq", "first audio codec is `CODEC`, e.g. aac, opus, ac3"},
		{"ne", "first audio codec is not `CODEC`"},
	}, nil, attrText(func(a *ffmpeg.FileAttrs) string { return a.AudioCodec })},
	{"ext", "string", []Op{
		{"eq", "file extension is `EXT`, without the dot, e.g. mkv"},
		{"ne", "file extension is not `EXT`"},
	}, nil, matchExt},
	{"height", "int", []Op{
		{"gt", "frame height is more than `N` pixels"},
		{"lt", "frame height is less than `N` pixels"},
		{"ge", "frame height is at least `N` pixels"},
		{"le", "frame height is at most `N` pixels"},
	}, checkInt, attrNumber(func(a *ffmpeg.FileAttrs) float64 { return float64(a.Height) })},
	{"width", "int", []Op{
		{"gt", "frame width is more than `N` pixels"},
		{"lt", "frame width is less than `N` pixels"},
	}, checkInt, attrNumber(func(a *ffmpeg.FileAttrs) float64 { return float64(a.Width) })},
	{"bitrate", "int", []Op{
		{"gt", "overall bitrate is more than `N` kbps"},
		{"lt", "overall bitrate is less than `N` kbps"},
	}, checkInt, attrNumber(func(a *ffmpeg.FileAttrs) float64 { return float64(a.BitRate) })},
	{"duration", "float", []Op{
		{"gt", "file is longer than `N` seconds"},
		{"lt", "file is shorter than `N` seconds"},
	}, checkFloat, attrNumber(func(a *ffmpeg.FileAttrs) float64 { return a.DurationS })},
	{"size", "string", []Op{
		{"gt", "file is larger than `SIZE`, e.g. 700MB, 5GB, 1.5GiB"},
		{"lt", "file is smaller than `SIZE`"},
	}, checkSize, matchSize},
	{"depth", "int", []Op{
		{"eq", "video bit depth is `N`: 8, 10 or 12"},
		{"gt", "video bit depth is more than `N`"},
		{"lt", "video bit depth is less than `N`"},
	}, checkInt, matchDepth},
	{"hdr", "string", []Op{
		{"eq", "dynamic range is `KIND`: sdr, hdr10, hlg or dv (Dolby Vision)"},
		{"ne", "dynamic range is not `KIND`; --hdr-ne sdr matches any HDR"},
	}, checkRange, matchRange},
	{"audio-lang", "string", []Op{
		{"eq", "an audio track is in language `LANG`, e.g. eng, en, jpn"},
		{"ne", "no audio track is tagged with language `LANG`"},
	}, checkLang, matchLang(func(t *ffmpeg.Tracks) []string { return t.Audio })},
	{"sub-lang", "string", []Op{
		{"eq", "a subtitle track is in language `LANG`"},
		{"ne", "no subtitle track is tagged with language `LANG`"},
	}, checkLang, matchLang(func(t *ffmpeg.Tracks) []string { return t.Subs })},
}

// Validate rejects a condition that smelt match has no flag for, or whose value
// its field cannot be compared with.
func (c Cond) Validate() error {
	_, err := c.field()
	return err
}

// Match reports whether f meets the condition. An error means the file could
// not be read, or the condition is not valid.
func (c Cond) Match(f *File) (bool, error) {
	field, err := c.field()
	if err != nil {
		return false, err
	}
	return field.match(f, c.Op, c.Value)
}

func (c Cond) field() (*Field, error) {
	i := slices.IndexFunc(Fields, func(f Field) bool { return f.Name == c.Field })
	if i < 0 {
		return nil, fmt.Errorf("unknown field %q", c.Field)
	}
	f := &Fields[i]
	var ops []string
	for _, op := range f.Ops {
		ops = append(ops, op.Name)
	}
	if !slices.Contains(ops, c.Op) {
		return nil, fmt.Errorf("operator %q not valid for field %q (valid: %s)", c.Op, c.Field, strings.Join(ops, ", "))
	}
	if f.check != nil {
		if err := f.check(c.Value); err != nil {
			return nil, fmt.Errorf("%s: %w", c.Field, err)
		}
	}
	return f, nil
}

// File is a file under test. Each probe runs at most once, when first needed.
type File struct {
	path   string
	attrs  func() (*ffmpeg.FileAttrs, error)
	hdr    func() (string, error)
	tracks func() (*ffmpeg.Tracks, error)
}

// NewFile prepares path for matching; ctx bounds the probes.
func NewFile(ctx context.Context, path string) *File {
	return &File{
		path:   path,
		attrs:  sync.OnceValues(func() (*ffmpeg.FileAttrs, error) { return ffmpeg.ProbeAttrs(ctx, path) }),
		hdr:    sync.OnceValues(func() (string, error) { return ffmpeg.ProbeRange(ctx, path) }),
		tracks: sync.OnceValues(func() (*ffmpeg.Tracks, error) { return ffmpeg.ProbeTracks(ctx, path) }),
	}
}

func checkInt(v string) error {
	if _, err := strconv.ParseInt(v, 10, 64); err != nil {
		return fmt.Errorf("needs a whole number, not %q", v)
	}
	return nil
}

func checkFloat(v string) error {
	if _, err := strconv.ParseFloat(v, 64); err != nil {
		return fmt.Errorf("needs a number of seconds, not %q", v)
	}
	return nil
}

func checkSize(v string) error {
	_, err := ParseSize(v)
	return err
}

func checkRange(v string) error {
	if !slices.Contains(ffmpeg.Ranges, v) {
		return fmt.Errorf("must be one of %s, not %q", strings.Join(ffmpeg.Ranges, ", "), v)
	}
	return nil
}

func checkLang(v string) error {
	_, err := ffmpeg.NormalizeLang(v)
	return err
}

func compare(have float64, op string, want float64) bool {
	switch op {
	case "eq":
		return have == want
	case "gt":
		return have > want
	case "lt":
		return have < want
	case "ge":
		return have >= want
	case "le":
		return have <= want
	}
	return false
}

func attrText(get func(*ffmpeg.FileAttrs) string) func(*File, string, string) (bool, error) {
	return func(f *File, op, value string) (bool, error) {
		a, err := f.attrs()
		return err == nil && (get(a) == value) == (op == "eq"), err
	}
}

func attrNumber(get func(*ffmpeg.FileAttrs) float64) func(*File, string, string) (bool, error) {
	return func(f *File, op, value string) (bool, error) {
		a, err := f.attrs()
		if err != nil {
			return false, err
		}
		want, err := strconv.ParseFloat(value, 64)
		return err == nil && compare(get(a), op, want), err
	}
}

func matchExt(f *File, op, value string) (bool, error) {
	ext := strings.TrimPrefix(filepath.Ext(f.path), ".")
	return strings.EqualFold(ext, value) == (op == "eq"), nil
}

func matchDepth(f *File, op, value string) (bool, error) {
	if a, err := f.attrs(); err != nil || a.BitDepth == 0 { // unknown matches nothing
		return false, err
	}
	return attrNumber(func(a *ffmpeg.FileAttrs) float64 { return float64(a.BitDepth) })(f, op, value)
}

func matchSize(f *File, op, value string) (bool, error) {
	want, err := ParseSize(value)
	if err != nil {
		return false, err
	}
	fi, err := os.Stat(f.path)
	return err == nil && compare(float64(fi.Size()), op, float64(want)), err
}

func matchRange(f *File, op, value string) (bool, error) {
	kind, err := f.hdr()
	return err == nil && (kind == value) == (op == "eq"), err
}

func matchLang(get func(*ffmpeg.Tracks) []string) func(*File, string, string) (bool, error) {
	return func(f *File, op, value string) (bool, error) {
		t, err := f.tracks()
		return err == nil && ffmpeg.HasLang(get(t), value) == (op == "eq"), err
	}
}
