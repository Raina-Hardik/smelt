package workflow

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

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

// validateValue rejects a value its field cannot be compared with, which would
// otherwise only surface as a rule that never matches.
func validateValue(field, value string) error {
	switch field {
	case "height", "width", "bitrate", "depth":
		if _, err := strconv.ParseInt(value, 10, 64); err != nil {
			return fmt.Errorf("%s needs a whole number, not %q", field, value)
		}
	case "duration":
		if _, err := strconv.ParseFloat(value, 64); err != nil {
			return fmt.Errorf("duration needs a number of seconds, not %q", value)
		}
	case "size":
		_, err := ParseSize(value)
		return err
	case "hdr":
		if !slices.Contains(ffmpeg.Ranges, value) {
			return fmt.Errorf("hdr must be one of %s, not %q", strings.Join(ffmpeg.Ranges, ", "), value)
		}
	case "audio-lang", "sub-lang":
		_, err := ffmpeg.NormalizeLang(value)
		return err
	}
	return nil
}
