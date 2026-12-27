package ffmpeg

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// DynamicHDRDirSuffix is appended to the encoded file's path to name the work
// directory metadata re-insertion uses, e.g. "movie.transcoded.mkv.hdr".
const DynamicHDRDirSuffix = ".hdr"

// DynamicHDRMarker identifies a re-insertion work directory as smelt's own,
// for `smelt clean`.
const DynamicHDRMarker = ".smelt-hdr"

// ProducesHEVC reports whether codec, an alias or an encoder name, encodes h265.
func ProducesHEVC(codec string) bool {
	c := strings.ToLower(codec)
	return CodecName(c) == "hevc" || strings.Contains(c, "hevc") || strings.Contains(c, "265")
}

// CanKeepDynamicHDR reports whether an output container can carry re-inserted
// Dolby Vision and HDR10+ metadata.
func CanKeepDynamicHDR(container string) bool {
	switch strings.ToLower(strings.TrimPrefix(container, ".")) {
	case "mkv", "mp4":
		return true
	}
	return false
}

// Tools lists the external programs re-inserting d's metadata needs.
func (d DynamicHDR) Tools() []string {
	var t []string
	if d.DolbyVision {
		t = append(t, "dovi_tool")
	}
	if d.HDR10Plus {
		t = append(t, "hdr10plus_tool")
	}
	return append(t, "mkvmerge")
}

// MissingTools returns the names in tools that are not on $PATH.
func MissingTools(tools []string) []string {
	var missing []string
	for _, t := range tools {
		if _, err := exec.LookPath(t); err != nil {
			missing = append(missing, t)
		}
	}
	return missing
}

// Reinject copies d's metadata from src into encoded, an h265 encode of src,
// replacing encoded with the result. The metadata is per frame, so the encode
// must have exactly the source's frames. The result is checked before it
// replaces encoded: every frame must carry the metadata again and the duration
// must be unchanged. Scratch files live in a work directory next to encoded,
// removed on return.
func Reinject(ctx context.Context, src, encoded string, d DynamicHDR) (err error) {
	work := encoded + DynamicHDRDirSuffix
	if err := os.RemoveAll(work); err != nil {
		return err
	}
	if err := os.MkdirAll(work, 0o755); err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(work) }()
	if err := os.WriteFile(filepath.Join(work, DynamicHDRMarker), nil, 0o644); err != nil {
		return err
	}
	in := func(name string) string { return filepath.Join(work, name) }

	srcMeta, err := extractMetadata(ctx, src, d, in("source"))
	if err != nil {
		return fmt.Errorf("read the source's %s metadata: %w", d.Kinds(), err)
	}
	if d.DolbyVision {
		switch srcMeta.dvProfile {
		case 5:
			return errors.New("profile 5 Dolby Vision can't be kept: its picture is not HDR10 or SDR underneath")
		case 7:
			// Profile 7's enhancement layer is gone after any re-encode;
			// mode 2 rewrites the RPUs for the base layer alone (profile 8.1).
			if err := os.WriteFile(in("mode2.json"), []byte(`{"mode": 2}`), 0o644); err != nil {
				return err
			}
			if err := tool(ctx, "dovi_tool", "editor", "-i", in("source.rpu"), "-j", in("mode2.json"), "-o", in("source81.rpu")); err != nil {
				return err
			}
			if err := os.Rename(in("source81.rpu"), in("source.rpu")); err != nil {
				return err
			}
		}
	}

	frames, fps, duration, err := videoTiming(ctx, encoded)
	if err != nil {
		return fmt.Errorf("read the encode: %w", err)
	}
	if frames != srcMeta.frames {
		return fmt.Errorf("the encode has %d frames but the source's metadata covers %d, so it can't be matched frame by frame", frames, srcMeta.frames)
	}

	cur := in("video.hevc")
	if err := tool(ctx, "ffmpeg", "-v", "error", "-i", encoded, "-map", "0:v:0", "-c:v", "copy",
		"-bsf:v", "hevc_mp4toannexb", "-f", "hevc", cur); err != nil {
		return err
	}
	if d.DolbyVision {
		next := in("dv.hevc")
		if err := tool(ctx, "dovi_tool", "inject-rpu", "-i", cur, "--rpu-in", in("source.rpu"), "-o", next); err != nil {
			return err
		}
		_ = os.Remove(cur)
		cur = next
	}
	if d.HDR10Plus {
		next := in("hdr10plus.hevc")
		if err := tool(ctx, "hdr10plus_tool", "inject", "-i", cur, "-j", in("source.json"), "-o", next); err != nil {
			return err
		}
		_ = os.Remove(cur)
		cur = next
	}

	// ffmpeg can't time a raw h265 stream with B-frames correctly, so
	// mkvmerge muxes it; audio, subtitles and chapters come from the encode.
	muxed := in("muxed.mkv")
	if err := tool(ctx, "mkvmerge", "-q", "-o", muxed, "--default-duration", "0:"+fps+"p", cur, "--no-video", encoded); err != nil {
		return err
	}
	_ = os.Remove(cur)
	result := muxed
	if ext := strings.ToLower(filepath.Ext(encoded)); ext != ".mkv" {
		tag := "hvc1"
		if d.DolbyVision {
			tag = "dvh1"
		}
		result = in("result" + ext)
		if err := tool(ctx, "ffmpeg", "-v", "error", "-i", muxed, "-map", "0", "-c", "copy",
			"-tag:v", tag, "-strict", "unofficial", result); err != nil {
			return err
		}
		_ = os.Remove(muxed)
	}

	if err := verifyReinjected(ctx, result, d, srcMeta.frames, duration, in("check")); err != nil {
		return fmt.Errorf("the metadata did not survive: %w", err)
	}
	return os.Rename(result, encoded)
}

type dynamicMeta struct {
	frames    int // frames the metadata covers
	dvProfile int
}

// extractMetadata reads src's video stream once, feeding it to every tool d
// needs. Dolby Vision RPUs land in base.rpu, HDR10+ metadata in base.json.
func extractMetadata(ctx context.Context, src string, d DynamicHDR, base string) (dynamicMeta, error) {
	var consumers [][]string
	if d.DolbyVision {
		consumers = append(consumers, []string{"dovi_tool", "extract-rpu", "-", "-o", base + ".rpu"})
	}
	if d.HDR10Plus {
		consumers = append(consumers, []string{"hdr10plus_tool", "extract", "-", "-o", base + ".json"})
	}
	if err := teeVideo(ctx, src, consumers...); err != nil {
		return dynamicMeta{}, err
	}
	var m dynamicMeta
	if d.DolbyVision {
		frames, profile, err := rpuInfo(ctx, base+".rpu")
		if err != nil {
			return m, err
		}
		m.frames, m.dvProfile = frames, profile
	}
	if d.HDR10Plus {
		frames, err := hdr10PlusFrames(base + ".json")
		if err != nil {
			return m, err
		}
		if d.DolbyVision && frames != m.frames {
			return m, fmt.Errorf("the source has Dolby Vision metadata for %d frames but HDR10+ for %d", m.frames, frames)
		}
		m.frames = frames
	}
	return m, nil
}

// verifyReinjected checks that every frame of path carries the metadata again
// and that it lasts as long as the encode did.
func verifyReinjected(ctx context.Context, path string, d DynamicHDR, frames int, duration float64, base string) error {
	m, err := extractMetadata(ctx, path, d, base)
	if err != nil {
		return err
	}
	if m.frames != frames {
		return fmt.Errorf("%d of %d frames carry it", m.frames, frames)
	}
	if d.DolbyVision {
		got, err := ProbeDynamicHDR(ctx, path)
		if err != nil {
			return err
		}
		if got.DVProfile == 0 {
			return errors.New("the Dolby Vision configuration record is missing")
		}
	}
	info, err := probe(ctx, path)
	if err != nil {
		return err
	}
	if got := info.Format.Duration.float(); math.Abs(got-duration) > math.Max(1, duration/200) {
		return fmt.Errorf("it lasts %.1fs but the encode lasted %.1fs", got, duration)
	}
	return nil
}

// teeVideo streams path's primary video as raw h265 into the stdin of every
// consumer command, reading the file once.
func teeVideo(ctx context.Context, path string, consumers ...[]string) error {
	src := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-i", path, "-map", "0:v:0",
		"-c:v", "copy", "-bsf:v", "hevc_mp4toannexb", "-f", "hevc", "-")
	var srcErr bytes.Buffer
	src.Stderr = &srcErr
	out, err := src.StdoutPipe()
	if err != nil {
		return err
	}
	type running struct {
		cmd    *exec.Cmd
		stdin  io.WriteCloser
		stderr *bytes.Buffer
	}
	var cmds []running
	var writers []io.Writer
	for _, c := range consumers {
		cmd := exec.CommandContext(ctx, c[0], c[1:]...)
		var stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stderr, &stderr
		stdin, err := cmd.StdinPipe()
		if err != nil {
			return err
		}
		if err := cmd.Start(); err != nil {
			return fmt.Errorf("%s: %w", c[0], err)
		}
		cmds = append(cmds, running{cmd, stdin, &stderr})
		writers = append(writers, stdin)
	}
	if err := src.Start(); err != nil {
		return err
	}
	_, copyErr := io.Copy(io.MultiWriter(writers...), out)
	for _, c := range cmds {
		_ = c.stdin.Close()
	}
	var errs []error
	for _, c := range cmds {
		if err := c.cmd.Wait(); err != nil {
			errs = append(errs, toolError(c.cmd.Args[0], err, c.stderr.String()))
		}
	}
	if err := src.Wait(); err != nil && copyErr == nil {
		errs = append(errs, toolError("ffmpeg", err, srcErr.String()))
	}
	if len(errs) == 0 && copyErr != nil {
		errs = append(errs, copyErr)
	}
	return errors.Join(errs...)
}

var (
	rpuFrames  = regexp.MustCompile(`(?m)^\s*Frames:\s*(\d+)`)
	rpuProfile = regexp.MustCompile(`(?m)^\s*Profile:\s*(\d+)`)
)

func rpuInfo(ctx context.Context, rpu string) (frames, profile int, err error) {
	out, err := exec.CommandContext(ctx, "dovi_tool", "info", "-i", rpu, "-s").CombinedOutput()
	if err != nil {
		return 0, 0, toolError("dovi_tool", err, string(out))
	}
	return parseRPUSummary(string(out))
}

func parseRPUSummary(s string) (frames, profile int, err error) {
	f, p := rpuFrames.FindStringSubmatch(s), rpuProfile.FindStringSubmatch(s)
	if f == nil || p == nil {
		return 0, 0, fmt.Errorf("unexpected dovi_tool info output: %s", truncate(s, 200))
	}
	frames, _ = strconv.Atoi(f[1])
	profile, _ = strconv.Atoi(p[1])
	return frames, profile, nil
}

func hdr10PlusFrames(path string) (int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	var m struct {
		SceneInfo []json.RawMessage `json:"SceneInfo"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return 0, fmt.Errorf("parse HDR10+ metadata: %w", err)
	}
	return len(m.SceneInfo), nil
}

// videoTiming counts path's video frames and reads its frame rate and duration.
func videoTiming(ctx context.Context, path string) (frames int, fps string, duration float64, err error) {
	out, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-select_streams", "v:0", "-count_packets",
		"-show_entries", "stream=nb_read_packets,r_frame_rate:format=duration", "-of", "json", path).Output()
	if err != nil {
		return 0, "", 0, err
	}
	var r struct {
		Streams []struct {
			Packets string `json:"nb_read_packets"`
			Rate    string `json:"r_frame_rate"`
		} `json:"streams"`
		Format struct {
			Duration seconds `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(out, &r); err != nil || len(r.Streams) == 0 {
		return 0, "", 0, fmt.Errorf("parse ffprobe output for %s", path)
	}
	frames, _ = strconv.Atoi(r.Streams[0].Packets)
	return frames, r.Streams[0].Rate, r.Format.Duration.float(), nil
}

// tool runs an external program, reporting its output if it fails. mkvmerge
// exits 1 for warnings, which still means a usable file.
func tool(ctx context.Context, name string, args ...string) error {
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	var exit *exec.ExitError
	if name == "mkvmerge" && errors.As(err, &exit) && exit.ExitCode() == 1 {
		return nil
	}
	if err != nil {
		return toolError(name, err, string(out))
	}
	return nil
}

func toolError(name string, err error, output string) error {
	if output = strings.TrimSpace(output); output != "" {
		return fmt.Errorf("%s: %w: %s", name, err, truncate(output, 300))
	}
	return fmt.Errorf("%s: %w", name, err)
}
