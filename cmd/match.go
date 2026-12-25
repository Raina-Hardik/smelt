package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Raina-Hardik/smelt/internal/ffmpeg"
	"github.com/Raina-Hardik/smelt/internal/workflow"
	"github.com/spf13/cobra"
)

var matchCmd = &cobra.Command{
	Use:   "match <file>",
	Short: "Test per-file conditions; exits 0 if all match, 1 if not",
	Long: `Test one or more conditions against a media file.
Exits 0 if ALL specified conditions are true, 1 otherwise.
With no flags, always exits 0.

Intended for use in generated program scripts:

    smelt each --src /mnt/media | while IFS= read -r f; do
        if smelt match "$f" --codec-ne hevc --height-gt 1080; then
            smelt do "$f" transcode --codec h265 --crf 24 -y
        fi
    done

Conditions are AND-combined. The command is intentionally silent on
mismatch so it is safe to use in shell if/elif chains.

Video conditions:
  --codec-eq CODEC    video codec equals (e.g. h264, hevc, av1, vp9)
  --codec-ne CODEC    video codec does not equal
  --height-gt N       frame height greater than N pixels
  --height-lt N       frame height less than N pixels
  --height-ge N       frame height greater than or equal to N pixels
  --height-le N       frame height less than or equal to N pixels
  --width-gt N        frame width greater than N pixels
  --width-lt N        frame width less than N pixels
  --bitrate-gt N      overall bitrate greater than N kbps
  --bitrate-lt N      overall bitrate less than N kbps

Audio conditions:
  --audio-eq CODEC    first audio codec equals (e.g. aac, opus, ac3)
  --audio-ne CODEC    first audio codec does not equal

Container/file conditions:
  --ext-eq EXT        file extension equals (without dot, e.g. mkv)
  --ext-ne EXT        file extension does not equal

Duration conditions:
  --duration-gt N     duration greater than N seconds
  --duration-lt N     duration less than N seconds

Size, colour and language conditions:
  --size-gt SIZE      file larger than SIZE (e.g. 700MB, 5GB, 1.5GiB)
  --size-lt SIZE      file smaller than SIZE
  --depth-eq N        video bit depth equals N (8, 10, 12)
  --depth-gt N        video bit depth greater than N
  --depth-lt N        video bit depth less than N
  --hdr-eq KIND       dynamic range is KIND: sdr, hdr10, hlg or dv (Dolby Vision)
  --hdr-ne KIND       dynamic range is not KIND (--hdr-ne sdr matches any HDR)
  --audio-lang-eq L   an audio track is in language L (e.g. eng, en, jpn)
  --audio-lang-ne L   no audio track is tagged with language L
  --sub-lang-eq L     a subtitle track is in language L
  --sub-lang-ne L     no subtitle track is tagged with language L`,
	Example: `  smelt match movie.mkv --codec-ne hevc
  smelt match movie.mkv --codec-ne hevc --height-gt 1080
  smelt match movie.mkv --audio-ne aac
  smelt match clip.mp4 --duration-lt 60`,
	Args:         cobra.ExactArgs(1),
	SilenceUsage: true,
	RunE:         runMatch,
}

func init() {
	registerMatchFlags(matchCmd)
	rootCmd.AddCommand(matchCmd)
}

func registerMatchFlags(cmd *cobra.Command) {
	cmd.Flags().String("codec-eq", "", "video codec equals")
	cmd.Flags().String("codec-ne", "", "video codec does not equal")
	cmd.Flags().Int64("height-gt", 0, "height greater than N")
	cmd.Flags().Int64("height-lt", 0, "height less than N")
	cmd.Flags().Int64("height-ge", 0, "height >= N")
	cmd.Flags().Int64("height-le", 0, "height <= N")
	cmd.Flags().Int64("width-gt", 0, "width greater than N")
	cmd.Flags().Int64("width-lt", 0, "width less than N")
	cmd.Flags().Int64("bitrate-gt", 0, "overall bitrate > N kbps")
	cmd.Flags().Int64("bitrate-lt", 0, "overall bitrate < N kbps")
	cmd.Flags().String("audio-eq", "", "first audio codec equals")
	cmd.Flags().String("audio-ne", "", "first audio codec does not equal")
	cmd.Flags().String("ext-eq", "", "file extension equals (without dot)")
	cmd.Flags().String("ext-ne", "", "file extension does not equal")
	cmd.Flags().Float64("duration-gt", 0, "duration > N seconds")
	cmd.Flags().Float64("duration-lt", 0, "duration < N seconds")
	cmd.Flags().String("size-gt", "", "file size > SIZE, e.g. 5GB")
	cmd.Flags().String("size-lt", "", "file size < SIZE, e.g. 700MB")
	cmd.Flags().Int64("depth-eq", 0, "video bit depth equals N")
	cmd.Flags().Int64("depth-gt", 0, "video bit depth > N")
	cmd.Flags().Int64("depth-lt", 0, "video bit depth < N")
	cmd.Flags().String("hdr-eq", "", "dynamic range is sdr|hdr10|hlg|dv")
	cmd.Flags().String("hdr-ne", "", "dynamic range is not sdr|hdr10|hlg|dv")
	cmd.Flags().String("audio-lang-eq", "", "an audio track is in this language")
	cmd.Flags().String("audio-lang-ne", "", "no audio track is tagged with this language")
	cmd.Flags().String("sub-lang-eq", "", "a subtitle track is in this language")
	cmd.Flags().String("sub-lang-ne", "", "no subtitle track is tagged with this language")
}

func runMatch(cmd *cobra.Command, args []string) error {
	path := args[0]

	// Determine which probes are needed before calling ffprobe.
	needsProbe := false
	checkFlag := func(name string) bool {
		f := cmd.Flags().Lookup(name)
		return f != nil && f.Changed
	}
	probeFlags := []string{
		"codec-eq", "codec-ne",
		"height-gt", "height-lt", "height-ge", "height-le",
		"width-gt", "width-lt",
		"bitrate-gt", "bitrate-lt",
		"audio-eq", "audio-ne",
		"duration-gt", "duration-lt",
		"depth-eq", "depth-gt", "depth-lt",
	}
	for _, f := range probeFlags {
		if checkFlag(f) {
			needsProbe = true
			break
		}
	}

	var attrs *ffmpeg.FileAttrs
	if needsProbe {
		var err error
		attrs, err = ffmpeg.ProbeAttrs(cmd.Context(), path)
		if err != nil {
			// Can't probe → treat as no-match (don't error; stay silent).
			os.Exit(1)
		}
	}

	// Extension checks don't need ffprobe.
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")

	matched, err := evalMatch(cmd, attrs, ext)
	if err == nil && matched {
		matched, err = evalFileMatch(cmd, path)
	}
	if err != nil {
		// Flag parse error — print and exit 2.
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if !matched {
		os.Exit(1)
	}
	return nil // exit 0
}

// evalFileMatch checks the conditions that need more than ProbeAttrs, running
// each probe only when a flag asks for it. An error is a bad flag value; a file
// that can't be probed simply doesn't match.
func evalFileMatch(cmd *cobra.Command, path string) (bool, error) {
	flags := map[string]string{}
	for _, field := range []string{"size", "hdr", "audio-lang", "sub-lang"} {
		for _, op := range []string{"eq", "ne", "gt", "lt"} {
			f := cmd.Flags().Lookup(field + "-" + op)
			if f == nil || !f.Changed {
				continue
			}
			v := f.Value.String()
			if err := workflow.ValidateRule(workflow.Rule{When: []workflow.Cond{{Field: field, Op: op, Value: v}}}); err != nil {
				return false, err
			}
			flags[f.Name] = v
		}
	}

	for _, op := range []string{"size-gt", "size-lt"} {
		v, ok := flags[op]
		if !ok {
			continue
		}
		want, _ := workflow.ParseSize(v)
		fi, err := os.Stat(path)
		if err != nil || (op == "size-gt" && fi.Size() <= want) || (op == "size-lt" && fi.Size() >= want) {
			return false, nil
		}
	}

	eq, hasEq := flags["hdr-eq"]
	ne, hasNe := flags["hdr-ne"]
	if hasEq || hasNe {
		kind, err := ffmpeg.ProbeRange(cmd.Context(), path)
		if err != nil || (hasEq && kind != eq) || (hasNe && kind == ne) {
			return false, nil
		}
	}

	var tracks *ffmpeg.Tracks
	for _, name := range []string{"audio-lang-eq", "audio-lang-ne", "sub-lang-eq", "sub-lang-ne"} {
		v, ok := flags[name]
		if !ok {
			continue
		}
		if tracks == nil {
			var err error
			if tracks, err = ffmpeg.ProbeTracks(cmd.Context(), path); err != nil {
				return false, nil
			}
		}
		langs := tracks.Audio
		if strings.HasPrefix(name, "sub-") {
			langs = tracks.Subs
		}
		if ffmpeg.HasLang(langs, v) != strings.HasSuffix(name, "-eq") {
			return false, nil
		}
	}
	return true, nil
}

func evalMatch(cmd *cobra.Command, a *ffmpeg.FileAttrs, ext string) (bool, error) {
	check := func(name string) (string, bool) {
		f := cmd.Flags().Lookup(name)
		if f == nil || !f.Changed {
			return "", false
		}
		return f.Value.String(), true
	}
	checkInt := func(name string) (int64, bool) {
		v, ok := check(name)
		if !ok {
			return 0, false
		}
		n, _ := strconv.ParseInt(v, 10, 64)
		return n, true
	}
	checkFloat := func(name string) (float64, bool) {
		v, ok := check(name)
		if !ok {
			return 0, false
		}
		f, _ := strconv.ParseFloat(v, 64)
		return f, true
	}

	if v, ok := check("codec-eq"); ok && a != nil {
		if a.VideoCodec != v {
			return false, nil
		}
	}
	if v, ok := check("codec-ne"); ok && a != nil {
		if a.VideoCodec == v {
			return false, nil
		}
	}
	if v, ok := checkInt("height-gt"); ok && a != nil {
		if a.Height <= v {
			return false, nil
		}
	}
	if v, ok := checkInt("height-lt"); ok && a != nil {
		if a.Height >= v {
			return false, nil
		}
	}
	if v, ok := checkInt("height-ge"); ok && a != nil {
		if a.Height < v {
			return false, nil
		}
	}
	if v, ok := checkInt("height-le"); ok && a != nil {
		if a.Height > v {
			return false, nil
		}
	}
	if v, ok := checkInt("width-gt"); ok && a != nil {
		if a.Width <= v {
			return false, nil
		}
	}
	if v, ok := checkInt("width-lt"); ok && a != nil {
		if a.Width >= v {
			return false, nil
		}
	}
	if v, ok := checkInt("bitrate-gt"); ok && a != nil {
		if a.BitRate <= v {
			return false, nil
		}
	}
	if v, ok := checkInt("bitrate-lt"); ok && a != nil {
		if a.BitRate >= v {
			return false, nil
		}
	}
	if v, ok := checkInt("depth-eq"); ok && a != nil && int64(a.BitDepth) != v {
		return false, nil
	}
	if v, ok := checkInt("depth-gt"); ok && a != nil && int64(a.BitDepth) <= v {
		return false, nil
	}
	if v, ok := checkInt("depth-lt"); ok && a != nil && (a.BitDepth == 0 || int64(a.BitDepth) >= v) {
		return false, nil
	}
	if v, ok := check("audio-eq"); ok && a != nil {
		if a.AudioCodec != v {
			return false, nil
		}
	}
	if v, ok := check("audio-ne"); ok && a != nil {
		if a.AudioCodec == v {
			return false, nil
		}
	}
	if v, ok := check("ext-eq"); ok {
		if ext != strings.ToLower(v) {
			return false, nil
		}
	}
	if v, ok := check("ext-ne"); ok {
		if ext == strings.ToLower(v) {
			return false, nil
		}
	}
	if v, ok := checkFloat("duration-gt"); ok && a != nil {
		if a.DurationS <= v {
			return false, nil
		}
	}
	if v, ok := checkFloat("duration-lt"); ok && a != nil {
		if a.DurationS >= v {
			return false, nil
		}
	}
	return true, nil
}
