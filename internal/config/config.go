package config

import (
	"cmp"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/Raina-Hardik/smelt/internal/ffmpeg"
	"github.com/Raina-Hardik/smelt/internal/thermal"
	"github.com/spf13/viper"
)

// MinChunkDuration is the shortest --chunk-duration accepted; shorter segments
// would multiply per-process startup cost for no thermal benefit.
const MinChunkDuration = 10 * time.Second

// Config holds the resolved configuration for a smelt run.
// Populated by Load() from viper's merged view of flags, env vars, and config.yaml.
type Config struct {
	// smelt section
	Workers   int
	LogLevel  string
	LogFormat string

	// transcode section
	Src              string
	Ext              []string
	Codec            string
	CRF              int
	Preset           string
	AudioCodec       string // audio codec alias or "copy" (default copy = stream-copy)
	AudioBitrate     string // e.g. "192k"; applied only when re-encoding audio
	HWAccel          string // auto|none|nvenc|qsv|vaapi|amf|videotoolbox
	HWDecode         string // auto|off; hw decode on the resolved encoder's device when probed decodable
	InPlace          bool
	SkipHardlinked   bool     // --inplace: skip files hardlinked elsewhere (avoid breaking the link)
	SkipSourceCodecs []string // skip files whose current video codec is in this list (e.g. av1)
	Force            bool     // re-transcode even when the output already exists
	Container        string   // --to: target container/format (e.g. mp4); empty keeps source
	OutputDir        string
	Suffix           string
	Profile          string
	ExtraArgs        []string      // raw ffmpeg passthrough args (--ffmpeg-arg + profile extra_args)
	DecodeThreads    int           // --decode-threads: caps decoder thread count (0 = ffmpeg default)
	AllowHDRLoss     bool          // --i-know-this-drops-hdr: required to transcode a detected Dolby Vision source
	KeepDynamicHDR   bool          // --keep-dynamic-hdr: re-insert Dolby Vision and HDR10+ metadata after encoding
	ChunkDuration    time.Duration // --chunk-duration: split sources into time ranges of ~this length (0 = off)
	ChunkCooldown    time.Duration // --chunk-cooldown: pause between consecutive segments

	MaxTemp string // --max-temp: off|auto|degrees Celsius

	AudioLangs []string // --audio-lang: keep only audio in these languages (empty = all)
	SubLangs   []string // --sub-lang: keep only subtitles in these languages (empty = all)
	MaxHeight  int      // --max-height: downscale taller video to this height (0 = never)

	// OnlyIfSmaller discards an encode that did not shrink the file and leaves
	// the original alone.
	OnlyIfSmaller bool   // --only-if-smaller
	SubtitleMode  string // "copy" (default) | "drop"
	DBPath        string // path to the SQLite history database; "" disables the DB

	// CLI-only flags (not in config.yaml)
	DryRun    bool
	AssumeYes bool   // -y: skip destructive-action confirmation prompts
	RunID     string // --run-id: ties this run to a dashboard tracking row in the DB
}

// Defaults returns a *Config populated with the same built-in defaults that
// Load() applies when no flags or config file are present. Tests
// start from it, because Load() reads global viper state.
func Defaults() *Config {
	return &Config{
		Workers:      runtime.NumCPU(),
		Suffix:       ".smelt",
		HWAccel:      "auto",
		HWDecode:     "auto",
		AudioCodec:   "copy",
		SubtitleMode: "copy",
		LogLevel:     "info",
		LogFormat:    "auto",
	}
}

// getStringSlice reads a list. A SMELT_ environment variable arrives split on
// spaces but not on commas, so mkv,mp4 and "mkv, mp4" are split here.
func getStringSlice(key string) []string {
	var out []string
	for _, v := range viper.GetStringSlice(key) {
		for part := range strings.SplitSeq(v, ",") {
			if part = strings.TrimSpace(part); part != "" {
				out = append(out, part)
			}
		}
	}
	return out
}

// Load reads the current viper state and returns a fully resolved Config.
func Load() *Config {
	profileExtra := applyProfile()

	workers := viper.GetInt("smelt.workers")
	if workers <= 0 {
		workers = runtime.NumCPU()
	}

	return &Config{
		Workers:   workers,
		LogLevel:  viper.GetString("smelt.log_level"),
		LogFormat: viper.GetString("smelt.log_format"),

		Src:              cmp.Or(viper.GetString("transcode.src"), "."),
		Ext:              getStringSlice("transcode.ext"),
		Codec:            viper.GetString("transcode.codec"),
		CRF:              viper.GetInt("transcode.crf"),
		Preset:           viper.GetString("transcode.preset"),
		AudioCodec:       cmp.Or(viper.GetString("transcode.audio_codec"), "copy"),
		AudioBitrate:     viper.GetString("transcode.audio_bitrate"),
		HWAccel:          cmp.Or(viper.GetString("transcode.hwaccel"), "auto"),
		HWDecode:         cmp.Or(viper.GetString("transcode.hwdecode"), "auto"),
		InPlace:          viper.GetBool("transcode.inplace"),
		SkipHardlinked:   viper.GetBool("transcode.skip_hardlinked"),
		SkipSourceCodecs: getStringSlice("transcode.skip_source_codecs"),
		Force:            viper.GetBool("transcode.force"),
		Container:        strings.TrimPrefix(viper.GetString("transcode.to"), "."),
		OutputDir:        viper.GetString("transcode.output_dir"),
		Suffix:           cmp.Or(viper.GetString("transcode.suffix"), ".smelt"),
		Profile:          viper.GetString("transcode.profile"),
		// Profile extra_args come first; CLI --ffmpeg-arg refine/append after.
		ExtraArgs:      append(profileExtra, viper.GetStringSlice("transcode.ffmpeg_args")...),
		DecodeThreads:  viper.GetInt("transcode.decode_threads"),
		AllowHDRLoss:   viper.GetBool("transcode.allow_hdr_loss"),
		KeepDynamicHDR: viper.GetBool("transcode.keep_dynamic_hdr"),
		ChunkDuration:  viper.GetDuration("transcode.chunk_duration"),
		ChunkCooldown:  viper.GetDuration("transcode.chunk_cooldown"),
		MaxTemp:        viper.GetString("transcode.max_temp"),

		SubtitleMode: viper.GetString("transcode.subs"),
		AudioLangs:   getStringSlice("transcode.audio_lang"),
		SubLangs:     getStringSlice("transcode.sub_lang"),
		MaxHeight:    viper.GetInt("transcode.max_height"),

		OnlyIfSmaller: viper.GetBool("transcode.only_if_smaller"),

		DBPath: viper.GetString("smelt.db"),

		DryRun:    viper.GetBool("transcode.dry_run"),
		AssumeYes: viper.GetBool("smelt.assume_yes"),
		RunID:     viper.GetString("smelt.run_id"),
	}
}

// applyProfile resolves the named --profile (built-in ∪ config.yaml) and
// registers each field it sets as a viper *default*. Because a bound flag only
// wins in viper when explicitly changed, this gives the intended precedence:
// explicit flag > profile > built-in default. Returns the profile's extra_args
// so Load can prepend them ahead of any CLI --ffmpeg-arg values.
func applyProfile() []string {
	name := viper.GetString("transcode.profile")
	if name == "" {
		return nil
	}
	p, ok := ResolveProfile(name)
	if !ok {
		return nil // unknown profile is reported by Config.Validate
	}
	if p.Codec != "" {
		viper.SetDefault("transcode.codec", p.Codec)
	}
	if p.CRF != nil {
		viper.SetDefault("transcode.crf", *p.CRF)
	}
	if p.Preset != "" {
		viper.SetDefault("transcode.preset", p.Preset)
	}
	if p.AudioCodec != "" {
		viper.SetDefault("transcode.audio_codec", p.AudioCodec)
	}
	if p.AudioBitrate != "" {
		viper.SetDefault("transcode.audio_bitrate", p.AudioBitrate)
	}
	if p.Container != "" {
		viper.SetDefault("transcode.to", p.Container)
	}
	if p.Subs != "" {
		viper.SetDefault("transcode.subs", p.Subs)
	}
	if p.MaxHeight > 0 {
		viper.SetDefault("transcode.max_height", p.MaxHeight)
	}
	return p.ExtraArgs
}

// Validate checks for mutually inconsistent configuration.
func (c *Config) Validate() error {
	if c.InPlace && c.OutputDir != "" {
		return errors.New("--inplace and --output-dir are mutually exclusive")
	}
	if c.InPlace && c.Container != "" {
		if c.Profile != "" {
			return fmt.Errorf("--inplace and --to (container change) are mutually exclusive; profile %q sets --to %s (clear it with --to \"\" or drop --inplace)", c.Profile, c.Container)
		}
		return errors.New("--inplace and --to (container change) are mutually exclusive")
	}
	if c.Profile != "" && !IsKnownProfile(c.Profile) {
		return fmt.Errorf("unknown profile %q; run `smelt profiles` to list built-in and configured profiles", c.Profile)
	}
	if !ffmpeg.IsKnownCodec(c.Codec) {
		return fmt.Errorf("unknown codec %q; valid: %s", c.Codec, strings.Join(ffmpeg.KnownCodecs(), ", "))
	}
	if c.KeepDynamicHDR && !ffmpeg.IsVideoCopy(c.Codec) {
		if !ffmpeg.ProducesHEVC(c.Codec) {
			return fmt.Errorf("--keep-dynamic-hdr needs --codec h265, not %q: Dolby Vision and HDR10+ metadata can only be re-inserted into an h265 stream", c.Codec)
		}
		if c.Container != "" && !ffmpeg.CanKeepDynamicHDR(c.Container) {
			return fmt.Errorf("--keep-dynamic-hdr needs an mkv or mp4 output, not --to %s", c.Container)
		}
	}
	if c.CRF < 0 || c.CRF > 51 {
		return fmt.Errorf("--crf %d out of range (0-51)", c.CRF)
	}
	if c.DecodeThreads < 0 {
		return fmt.Errorf("--decode-threads %d must be >= 0", c.DecodeThreads)
	}
	if c.ChunkDuration < 0 || (c.ChunkDuration > 0 && c.ChunkDuration < MinChunkDuration) {
		return fmt.Errorf("--chunk-duration %s must be 0 (off) or at least %s", c.ChunkDuration, MinChunkDuration)
	}
	if c.ChunkCooldown < 0 {
		return fmt.Errorf("--chunk-cooldown %s must be >= 0", c.ChunkCooldown)
	}
	if _, err := thermal.ParseLimit(c.MaxTemp); err != nil {
		return err
	}
	if !ffmpeg.IsKnownHWAccel(c.HWAccel) {
		return fmt.Errorf("unknown --hwaccel %q; valid: auto, none, nvenc, qsv, vaapi, amf, videotoolbox", c.HWAccel)
	}
	switch strings.ToLower(c.HWDecode) {
	case "", "auto", "off": // "" == auto (Load defaults it)
	default:
		return fmt.Errorf("unknown --hwdecode %q; valid: auto, off", c.HWDecode)
	}
	if c.AudioCodec != "" && !ffmpeg.IsKnownAudioCodec(c.AudioCodec) { // "" == copy (Load defaults it)
		return fmt.Errorf("unknown --audio-codec %q; valid: %s", c.AudioCodec, strings.Join(ffmpeg.KnownAudioCodecs(), ", "))
	}
	for _, l := range append(append([]string{}, c.AudioLangs...), c.SubLangs...) {
		if _, err := ffmpeg.NormalizeLang(l); err != nil {
			return fmt.Errorf("--audio-lang/--sub-lang: %w", err)
		}
	}
	if ffmpeg.IsVideoCopy(c.Codec) {
		switch {
		case c.MaxHeight != 0:
			return errors.New("--codec copy cannot be combined with --max-height: scaling needs a re-encode")
		case c.ChunkDuration != 0:
			return errors.New("--codec copy cannot be combined with --chunk-duration: there is nothing to encode")
		case hasVideoFilter(c.ExtraArgs):
			return errors.New("--codec copy cannot be combined with a video filter --ffmpeg-arg: filtering needs a re-encode")
		}
	}
	if c.MaxHeight != 0 {
		if c.MaxHeight < 144 || c.MaxHeight%2 != 0 {
			return fmt.Errorf("--max-height %d must be 0 (off) or an even number of at least 144", c.MaxHeight)
		}
		if hasVideoFilter(c.ExtraArgs) {
			from := ""
			if p, ok := ResolveProfile(c.Profile); ok && p.MaxHeight == c.MaxHeight {
				from = fmt.Sprintf(" (profile %q sets --max-height %d; clear it with --max-height 0)", c.Profile, c.MaxHeight)
			}
			return fmt.Errorf("--max-height cannot be combined with a -vf or -filter:v --ffmpeg-arg, which would replace it%s", from)
		}
	}
	switch strings.ToLower(c.SubtitleMode) {
	case "", "copy", "drop":
	default:
		return fmt.Errorf("unknown --subs %q; valid: copy, drop", c.SubtitleMode)
	}
	return nil
}

// hasVideoFilter reports whether raw ffmpeg args set their own video filter
// chain, which replaces the one smelt builds.
func hasVideoFilter(args []string) bool {
	for _, a := range args {
		switch a {
		case "-vf", "-filter:v", "-filter:v:0", "-filter_complex", "-lavfi":
			return true
		}
	}
	return false
}
