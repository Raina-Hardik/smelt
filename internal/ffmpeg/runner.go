package ffmpeg

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ProgressEvent carries live transcoding progress for a single file.
type ProgressEvent struct {
	FilePath string
	Current  time.Duration
	Total    time.Duration
	Percent  float64       // 0.0–1.0; 0 if total is unknown
	Speed    float64       // ffmpeg's realtime multiplier (e.g. 1.02 for "1.02x"); 0 if unknown
	ETA      time.Duration // estimated time remaining; 0 if Total or Speed is unknown
}

// EncodeSpec is the resolved input contract for one ffmpeg invocation. It is
// built by the worker from a *config.Config (with any profile already merged),
// keeping this package ignorant of config/viper. Grow this struct rather than
// the Run signature when adding encode options.
type EncodeSpec struct {
	Codec         string   // alias (h264|h265|av1|vp9) or a raw encoder name
	CRF           int      // constant rate factor
	Preset        string   // encoder preset; ignored by codecs that don't take one
	Container     string   // output container (e.g. mp4); drives container-specific muxer flags
	Encoder       string   // resolved concrete encoder (e.g. hevc_nvenc); empty → software from Codec
	Backend       string   // hw backend (nvenc|qsv|vaapi|amf|videotoolbox); "" → software
	ScaleWidth    int      // output width matching ScaleHeight; only backends that cannot derive it use it
	ScaleHeight   int      // downscale to this height, keeping the aspect ratio; 0 = keep the source size
	AudioCodec    string   // audio codec alias (aac|opus|…) or "copy"/"" to stream-copy
	AudioBitrate  string   // e.g. "192k"; applied only when re-encoding audio
	SubtitleMode  string   // "copy" (default) | "drop"; controls subtitle stream handling
	AudioTracks   []int    // audio streams to keep, by position; nil = all
	SubTracks     []int    // subtitle streams to keep, by position; nil = all, empty = none
	DecodeThreads int      // 0 = ffmpeg default; caps the decoder's thread count (pre -i, unlike --ffmpeg-arg)
	ExtraArgs     []string // raw passthrough args (--ffmpeg-arg / profile extra_args)

	// DecodeBackend selects hardware decode: "" = software decode; otherwise it
	// must equal Backend (same-device invariant — decode happens on the exact
	// device the encoder uses; frames never cross a device boundary).
	DecodeBackend string
	// SourceBitDepth is 10 for 10-bit sources riding the hardware pipeline
	// (drives p010 upload and the encoder's main10 profile flag); 0/8 otherwise.
	SourceBitDepth int
	// HDR is the source's HDR signalling (nil for SDR). When set, colour tags
	// and static metadata are carried through the encode.
	HDR *HDRInfo

	// ChunkDuration > 0 splits long sources into time ranges of about
	// this length, each encoded by its own ffmpeg process. ChunkCooldown is the
	// pause between consecutive segments (0 = none).
	ChunkDuration time.Duration
	ChunkCooldown time.Duration

	// Attach, when set, is called with every ffmpeg process that is started for
	// this file; the function it returns is called once that process has ended
	// its output, before it is waited for.
	Attach func(context.Context, *os.Process) (detach func())
}

// ExecError means ffmpeg ran but exited non-zero.
type ExecError struct {
	FilePath string
	ExitCode int
	Stderr   string
}

func (e *ExecError) Error() string {
	return fmt.Sprintf("ffmpeg exit %d for %q: %s", e.ExitCode, e.FilePath, truncate(e.Stderr, 200))
}

// OSError wraps failures that happen before or after ffmpeg executes.
type OSError struct {
	FilePath string
	Err      error
}

func (e *OSError) Error() string { return fmt.Sprintf("OS error for %q: %v", e.FilePath, e.Err) }
func (e *OSError) Unwrap() error { return e.Err }

// Run transcodes src → dst using spec, calling onProgress for each parsed
// progress line. onProgress may be nil. ctx cancellation kills ffmpeg. With
// spec.ChunkDuration set and a source long enough to split, the transcode runs
// as a series of bounded segment encodes (see runChunked).
func Run(ctx context.Context, src, dst string, spec EncodeSpec, onProgress func(ProgressEvent)) error {
	info, err := probe(ctx, src)
	if err != nil {
		info = &mediaInfo{} // ffmpeg itself reports what is wrong with the file
	}
	total := info.Format.Duration.duration()

	if spec.ChunkDuration > 0 && total > 2*spec.ChunkDuration {
		done, err := runChunked(ctx, src, dst, spec, total, info.videoStartOffset(), onProgress)
		if done || err != nil {
			return err
		}
		// Too short to split into two chunks: fall through to one pass.
	}
	return execFFmpeg(ctx, src, buildArgs(src, dst, spec), spec, total, onProgress)
}

// execFFmpeg runs ffmpeg with args, parsing progress against total. src labels
// progress events and errors.
func execFFmpeg(ctx context.Context, src string, args []string, spec EncodeSpec, total time.Duration, onProgress func(ProgressEvent)) error {
	args = append([]string{"-nostats", "-progress", "pipe:1"}, args...)
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	// The parent-death signal follows the thread that started the child, so
	// that thread has to outlive it.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dieWithParent(cmd)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return &OSError{FilePath: src, Err: err}
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return &OSError{FilePath: src, Err: err}
	}

	detach := func() {}
	if spec.Attach != nil {
		detach = spec.Attach(ctx, cmd.Process)
	}
	readProgress(stdout, src, total, onProgress)
	detach()
	waitErr := cmd.Wait()

	if waitErr != nil {
		if exitErr, ok := waitErr.(*exec.ExitError); ok {
			return &ExecError{
				FilePath: src,
				ExitCode: exitErr.ExitCode(),
				Stderr:   stderr.String(),
			}
		}
		return &OSError{FilePath: src, Err: waitErr}
	}
	return nil
}

// readProgress turns ffmpeg's -progress output into events until it ends. Each
// report is a block of key=value lines closed by a "progress" line; values are
// "N/A" until the first frame is written.
func readProgress(r io.Reader, src string, total time.Duration, onProgress func(ProgressEvent)) {
	report := map[string]string{}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		k, v, _ := strings.Cut(sc.Text(), "=")
		report[k] = strings.TrimSpace(v)
		if k != "progress" || onProgress == nil {
			continue
		}
		us, err := strconv.ParseInt(report["out_time_us"], 10, 64)
		if err != nil || us < 0 {
			continue
		}
		ev := ProgressEvent{FilePath: src, Current: time.Duration(us) * time.Microsecond, Total: total}
		ev.Speed, _ = strconv.ParseFloat(strings.TrimSuffix(report["speed"], "x"), 64)
		if total > 0 {
			ev.Percent = min(1, float64(ev.Current)/float64(total))
		}
		if total > ev.Current && ev.Speed > 0 {
			ev.ETA = time.Duration(float64(total-ev.Current) / ev.Speed)
		}
		onProgress(ev)
	}
}

func buildArgs(src, dst string, spec EncodeSpec) []string {
	args := []string{"-hide_banner"}
	args = append(args, preInputArgs(spec)...)
	args = append(args, "-i", src)
	args = append(args, streamMapArgs(spec)...)
	args = append(args, videoFilterArgs(spec)...)
	args = append(args, rateControlArgs(spec)...)
	args = append(args, hdrArgs(spec)...)
	args = append(args, audioArgs(spec)...)
	args = append(args, containerArgs(spec)...)
	args = append(args, spec.ExtraArgs...)
	args = append(args, "-y", dst)
	return args
}

// streamMapArgs emits the -map flags that control which streams are included in
// the output. We always select the primary video stream and all audio streams so
// multi-track files are preserved. Subtitles are copied by default and dropped
// with --subs=drop (or when the output container does not support them, handled
// at the user level via --subs).
func streamMapArgs(spec EncodeSpec) []string {
	args := []string{
		"-map", "0:v:0", // primary video stream only (avoids multi-video-stream edge cases)
	}
	args = append(args, trackMaps(0, "a", spec.AudioTracks)...) // default: all; optional so audio-less sources encode
	if strings.EqualFold(spec.SubtitleMode, "drop") {
		args = append(args, "-sn")
	} else {
		args = append(append(args, trackMaps(0, "s", spec.SubTracks)...), "-c:s", "copy")
	}
	return append(args, attachmentArgs(0, spec)...)
}

// attachmentArgs keeps files embedded in input, which are mostly the fonts that
// styled subtitles need. Only Matroska outputs can hold them.
func attachmentArgs(input int, spec EncodeSpec) []string {
	if !strings.EqualFold(spec.Container, "mkv") || strings.EqualFold(spec.SubtitleMode, "drop") {
		return nil
	}
	return []string{"-map", strconv.Itoa(input) + ":t?", "-c:t", "copy"}
}

// videoEncoder returns the resolved encoder, or the software encoder for the codec.
func videoEncoder(spec EncodeSpec) string {
	if spec.Encoder != "" {
		return spec.Encoder
	}
	return codecFlag(spec.Codec)
}

// preInputArgs are flags that must precede -i: the hardware decode block, the
// encoder's device selection, and the decoder thread cap. With hardware decode
// active (DecodeBackend != "", always equal to Backend), decoded frames stay
// in device memory and feed the encoder directly; -threads is pointless there
// and omitted for a clean command line — it still applies on every
// software-decode path.
func preInputArgs(spec EncodeSpec) []string {
	if args := hwDecodeArgs(spec.DecodeBackend); args != nil {
		return args
	}
	var args []string
	if spec.DecodeThreads > 0 {
		args = append(args, "-threads", strconv.Itoa(spec.DecodeThreads))
	}
	switch spec.Backend {
	case "vaapi":
		args = append(args, "-vaapi_device", vaapiDevice())
	case "qsv":
		args = append(args, "-init_hw_device", "qsv=qsv:hw_any")
	}
	return args
}

// videoFilterArgs uploads frames to GPU memory where the backend requires it.
// With hardware decode, frames are already device surfaces — no filter. The
// software-decode VAAPI upload is bit-depth aware: nv12 (8-bit) / p010
// (10-bit), so 10-bit sources are not silently flattened to 8-bit.
//
// Downscaling (ScaleHeight) runs on whichever side holds the frames. scale_qsv
// has no "-2" (even, aspect-preserving) width, so the caller supplies one.
func videoFilterArgs(spec EncodeSpec) []string {
	scale := spec.ScaleHeight > 0
	switch spec.DecodeBackend {
	case "":
	case "vaapi":
		if scale {
			return []string{"-vf", fmt.Sprintf("scale_vaapi=w=-2:h=%d", spec.ScaleHeight)}
		}
		return nil
	case "qsv":
		if scale {
			return []string{"-vf", fmt.Sprintf("scale_qsv=w=%d:h=%d", spec.ScaleWidth, spec.ScaleHeight)}
		}
		return nil
	case "nvenc":
		if scale {
			return []string{"-vf", fmt.Sprintf("scale_cuda=w=-2:h=%d", spec.ScaleHeight)}
		}
		return nil
	default:
		return nil
	}
	var filters []string
	if scale {
		filters = append(filters, fmt.Sprintf("scale=-2:%d", spec.ScaleHeight))
	}
	if spec.Backend == "vaapi" {
		format := "format=nv12"
		if spec.SourceBitDepth == 10 {
			format = "format=p010"
		}
		filters = append(filters, format, "hwupload")
	}
	if len(filters) == 0 {
		return nil
	}
	return []string{"-vf", strings.Join(filters, ",")}
}

// tenBitProfileArgs is the per-encoder-family flag that selects a 10-bit
// encode profile, keyed by the probed truth: hevc encoders need an explicit
// main10; av1 hardware encoders take 10-bit input with no -profile:v at all
// (validated on av1_nvenc / av1_qsv / av1_vaapi).
func tenBitProfileArgs(encoder string) []string {
	if strings.HasPrefix(encoder, "hevc_") {
		return []string{"-profile:v", "main10"}
	}
	return nil
}

// containerArgs adds muxer flags that make a container "just work". For mp4 it
// enables faststart (web streaming) and tags HEVC as hvc1 for Apple compatibility.
func containerArgs(spec EncodeSpec) []string {
	switch strings.ToLower(spec.Container) {
	case "mp4", "m4v", "mov":
		args := []string{"-movflags", "+faststart"}
		if codecFlag(spec.Codec) == "libx265" {
			args = append(args, "-tag:v", "hvc1")
		}
		return args
	default:
		return nil
	}
}

// rateControlArgs builds the video-encoder flags. Rate control differs per
// encoder: x264/x265/SVT-AV1 take -crf (+ -preset); libvpx-vp9 needs -b:v 0
// alongside -crf and has no string preset. The preset is translated into the
// target encoder's namespace (see encoderPreset) rather than forwarded raw.
func rateControlArgs(spec EncodeSpec) []string {
	enc := videoEncoder(spec)
	args := []string{"-c:v", enc}
	if IsVideoCopy(enc) {
		return args
	}
	crf := strconv.Itoa(spec.CRF)
	switch spec.Backend {
	case "nvenc":
		args = append(args, "-rc", "vbr", "-cq", crf)
	case "qsv":
		args = append(args, "-q:v", crf) // CQP; ICQ (-global_quality) unsupported on integrated Intel GPUs
	case "vaapi":
		args = append(args, "-rc_mode", "CQP", "-qp", crf)
	case "amf":
		args = append(args, "-rc", "cqp", "-qp_i", crf, "-qp_p", crf)
	case "videotoolbox":
		args = append(args, "-q:v", crf)
	default: // software
		args = append(args, "-crf", crf)
		if enc == "libvpx-vp9" {
			args = append(args, "-b:v", "0")
		}
	}
	if spec.Backend != "" && spec.SourceBitDepth == 10 {
		args = append(args, tenBitProfileArgs(enc)...)
	}
	if p := encoderPreset(spec.Backend, enc, spec.Preset); p != "" {
		args = append(args, "-preset", p)
	}
	return args
}

// encoderPreset maps a requested preset into the namespace the target encoder
// accepts, returning "" to omit -preset (use the encoder default) when there is
// no sensible mapping. ffmpeg rejects cross-family preset names — e.g. x264's
// "superfast" on NVENC, or any name on SVT-AV1 which wants a number — so we
// never forward an incompatible value.
func encoderPreset(backend, encoder, preset string) string {
	if preset == "" {
		return ""
	}
	switch backend {
	case "nvenc":
		return nvencPreset(preset)
	case "qsv":
		return qsvPreset(preset)
	case "":
		switch encoder {
		case "libx264", "libx265": // native x264-family namespace
			return preset
		case "libsvtav1": // wants an integer 0–13
			if _, err := strconv.ParseUint(preset, 10, 8); err == nil {
				return preset
			}
			return svtPreset(preset)
		}
	}
	return "" // vaapi/amf/videotoolbox/vp9: no -preset
}

// nvencPreset maps x264-style speed names onto NVENC's named presets and passes
// NVENC-native presets (p1–p7, hq, ll, …) through unchanged.
func nvencPreset(p string) string {
	switch p {
	case "ultrafast", "superfast", "veryfast", "faster", "fast":
		return "fast"
	case "medium":
		return "medium"
	case "slow", "slower", "veryslow":
		return "slow"
	}
	return p
}

// qsvPreset maps the two x264 names QSV lacks; the rest (veryfast…veryslow) are
// already valid QSV presets.
func qsvPreset(p string) string {
	switch p {
	case "ultrafast", "superfast":
		return "veryfast"
	}
	return p
}

// svtPreset maps x264-style names to SVT-AV1 preset numbers (0 slowest – 13
// fastest); an unknown name yields "" so the encoder uses its default.
func svtPreset(p string) string {
	switch p {
	case "ultrafast":
		return "12"
	case "superfast":
		return "11"
	case "veryfast":
		return "10"
	case "faster":
		return "9"
	case "fast":
		return "8"
	case "medium":
		return "6"
	case "slow":
		return "4"
	case "slower":
		return "3"
	case "veryslow":
		return "2"
	}
	return ""
}

// Preset menus offered for each encoder family, fastest→slowest, plus a sane
// default. The TUI shows only the set valid for the resolved encoder; CLI input
// is still normalized by encoderPreset. nil means the encoder takes no -preset.
var (
	x264Presets  = []string{"ultrafast", "superfast", "veryfast", "faster", "fast", "medium", "slow", "slower", "veryslow"}
	nvencPresets = []string{"p1", "p2", "p3", "p4", "p5", "p6", "p7"}
	qsvPresets   = []string{"veryfast", "faster", "fast", "medium", "slow", "slower", "veryslow"}
	svtPresets   = []string{"2", "4", "6", "8", "10", "12"}
)

// PresetsFor returns the presets smelt offers for a resolved encoder/backend, or
// nil when the encoder takes no -preset (vp9, vaapi, amf, videotoolbox).
func PresetsFor(backend, encoder string) []string {
	switch backend {
	case "nvenc":
		return nvencPresets
	case "qsv":
		return qsvPresets
	case "":
		switch encoder {
		case "libx264", "libx265":
			return x264Presets
		case "libsvtav1":
			return svtPresets
		}
	}
	return nil
}

// DefaultPreset is the preset to fall back to when the current one isn't valid
// for a (newly resolved) encoder. "" when the encoder takes no preset.
func DefaultPreset(backend, encoder string) string {
	switch backend {
	case "nvenc":
		return "p5"
	case "qsv":
		return "medium"
	case "":
		switch encoder {
		case "libx264", "libx265":
			return "medium"
		case "libsvtav1":
			return "8"
		}
	}
	return ""
}

// audioArgs builds the audio-stream flags. The default (copy/"") stream-copies
// the audio untouched; any other codec re-encodes, optionally at -b:a bitrate.
func audioArgs(spec EncodeSpec) []string {
	if spec.AudioCodec == "" || strings.EqualFold(spec.AudioCodec, "copy") {
		return []string{"-c:a", "copy"}
	}
	args := []string{"-c:a", audioCodecFlag(spec.AudioCodec)}
	if spec.AudioBitrate != "" {
		args = append(args, "-b:a", spec.AudioBitrate)
	}
	return args
}

// audioCodecAliases maps user-facing audio codec names to ffmpeg encoders.
var audioCodecAliases = map[string]string{
	"copy": "copy",
	"aac":  "aac",
	"opus": "libopus",
	"mp3":  "libmp3lame",
	"ac3":  "ac3",
	"flac": "flac",
}

func audioCodecFlag(codec string) string {
	if enc, ok := audioCodecAliases[strings.ToLower(codec)]; ok {
		return enc
	}
	return codec // passthrough for raw encoder names
}

// IsKnownAudioCodec reports whether codec is a recognized audio alias.
func IsKnownAudioCodec(codec string) bool {
	_, ok := audioCodecAliases[strings.ToLower(codec)]
	return ok
}

// KnownAudioCodecs returns the recognized audio aliases, sorted.
func KnownAudioCodecs() []string {
	return slices.Sorted(maps.Keys(audioCodecAliases))
}

// codecAliases maps user-facing codec names to ffmpeg software encoders.
var codecAliases = map[string]string{
	"h265": "libx265",
	"hevc": "libx265",
	"h264": "libx264",
	"avc":  "libx264",
	"av1":  "libsvtav1",
	"vp9":  "libvpx-vp9",
	"copy": "copy",
}

// IsVideoCopy reports whether codec keeps the video stream untouched.
func IsVideoCopy(codec string) bool { return strings.EqualFold(codec, "copy") }

func codecFlag(codec string) string {
	if enc, ok := codecAliases[strings.ToLower(codec)]; ok {
		return enc
	}
	return codec // passthrough for raw encoder names
}

// IsKnownCodec reports whether codec is a recognized alias.
func IsKnownCodec(codec string) bool {
	_, ok := codecAliases[strings.ToLower(codec)]
	return ok
}

// KnownCodecs returns the recognized codec aliases, sorted.
func KnownCodecs() []string {
	return slices.Sorted(maps.Keys(codecAliases))
}

// CheckDeps returns an error if ffmpeg or ffprobe are not found on PATH.
func CheckDeps() error {
	for _, bin := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			return fmt.Errorf("%s not found on PATH — install ffmpeg (https://ffmpeg.org/download.html)", bin)
		}
	}
	return nil
}

// HWPipelineBitDepth returns 8 or 10 for the 4:2:0 pixel formats the hardware
// pipeline supports, and 0 for everything else (12-bit, 4:2:2, 4:4:4, exotic
// formats) — those always take the software pipeline; no p010 mapping is
// attempted for them.
func HWPipelineBitDepth(pixFmt string) int {
	switch pixFmt {
	case "yuv420p", "yuvj420p", "nv12", "nv21":
		return 8
	case "yuv420p10le", "p010le":
		return 10
	}
	return 0
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}
