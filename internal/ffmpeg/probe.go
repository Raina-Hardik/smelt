package ffmpeg

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// mediaInfo is the part of ffprobe's JSON report smelt uses. Fields ffprobe
// does not know are left out of the report and stay empty.
type mediaInfo struct {
	Streams []stream `json:"streams"`
	Format  struct {
		Duration  seconds `json:"duration"`
		StartTime seconds `json:"start_time"`
		BitRate   string  `json:"bit_rate"`
	} `json:"format"`
}

type stream struct {
	Type      string            `json:"codec_type"`
	Codec     string            `json:"codec_name"`
	Profile   string            `json:"profile"`
	PixFmt    string            `json:"pix_fmt"`
	Width     int64             `json:"width"`
	Height    int64             `json:"height"`
	StartTime seconds           `json:"start_time"`
	Tags      map[string]string `json:"tags"`
	SideData  []struct {
		Type      string `json:"side_data_type"`
		DVProfile int    `json:"dv_profile"`
	} `json:"side_data_list"`
}

// seconds is one of ffprobe's decimal strings.
type seconds string

func (s seconds) float() float64 {
	f, _ := strconv.ParseFloat(string(s), 64)
	return f
}

func (s seconds) duration() time.Duration { return time.Duration(s.float() * float64(time.Second)) }

const probeEntries = "stream=codec_type,codec_name,profile,pix_fmt,width,height,start_time" +
	":stream_tags=language:stream_side_data=side_data_type,dv_profile:format=duration,start_time,bit_rate"

// probe reads path's streams and container. An error means that ffprobe could
// not open the file.
func probe(ctx context.Context, path string) (*mediaInfo, error) {
	out, err := exec.CommandContext(ctx, "ffprobe",
		"-v", "error", "-show_entries", probeEntries, "-of", "json", path,
	).Output()
	if err != nil {
		return nil, err
	}
	return parseProbe(out)
}

func parseProbe(out []byte) (*mediaInfo, error) {
	m := &mediaInfo{}
	if err := json.Unmarshal(out, m); err != nil {
		return nil, fmt.Errorf("parse ffprobe output: %w", err)
	}
	return m, nil
}

// first returns the first stream of a kind ("video", "audio"), which for video
// is the one smelt encodes; later ones are cover art. It is empty if there is
// none.
func (m *mediaInfo) first(kind string) stream {
	for _, s := range m.Streams {
		if s.Type == kind {
			return s
		}
	}
	return stream{}
}

// FileHealth summarises the result of a quick ffprobe health check.
type FileHealth struct {
	HasVideo bool
	Duration time.Duration
}

// ProbeHealth returns basic information about path. An error means ffprobe
// could not open the file — i.e. the file is corrupt or unreadable. A nil error
// with HasVideo=false means the container is valid but carries no video stream
// (e.g. audio-only).
func ProbeHealth(ctx context.Context, path string) (*FileHealth, error) {
	m, err := probe(ctx, path)
	if err != nil {
		return nil, err
	}
	return &FileHealth{HasVideo: m.first("video").Type != "", Duration: m.Format.Duration.duration()}, nil
}

// ProbeDolbyVision reports whether the primary video stream is Dolby Vision.
// A plain re-encode drops the RPU layer, so this gates the
// --i-know-this-drops-hdr safety check. Errors propagate so callers can choose
// whether to fail closed or open on an unreadable file.
func ProbeDolbyVision(ctx context.Context, path string) (bool, error) {
	d, err := ProbeDynamicHDR(ctx, path)
	return d.DolbyVision, err
}

// DynamicHDR is the per-frame HDR metadata a source's primary video stream
// carries, which a plain re-encode drops.
type DynamicHDR struct {
	DolbyVision bool
	DVProfile   int // from the configuration record; 0 when the file has none
	HDR10Plus   bool
	Codec       string // the stream's codec, e.g. hevc
	Height      int
}

// Any reports whether the stream carries Dolby Vision or HDR10+ metadata.
func (d DynamicHDR) Any() bool { return d.DolbyVision || d.HDR10Plus }

// Kinds names the metadata present, e.g. "Dolby Vision and HDR10+".
func (d DynamicHDR) Kinds() string {
	switch {
	case d.DolbyVision && d.HDR10Plus:
		return "Dolby Vision and HDR10+"
	case d.DolbyVision:
		return "Dolby Vision"
	case d.HDR10Plus:
		return "HDR10+"
	}
	return ""
}

// ProbeDynamicHDR reads the configuration record and the first frame's side
// data. The frame decides too because some muxers leave out the Dolby Vision
// configuration record while the stream still carries RPUs, and HDR10+ only
// ever shows on frames.
func ProbeDynamicHDR(ctx context.Context, path string) (DynamicHDR, error) {
	m, err := probe(ctx, path)
	if err != nil {
		return DynamicHDR{}, err
	}
	v := m.first("video")
	d := DynamicHDR{Codec: v.Codec, Height: int(v.Height)}
	for _, sd := range v.SideData {
		if sd.Type == "DOVI configuration record" {
			d.DolbyVision, d.DVProfile = true, sd.DVProfile
		}
	}
	if v.Codec != "hevc" && v.Codec != "av1" {
		return d, nil
	}
	out, err := exec.CommandContext(ctx, "ffprobe",
		"-v", "error", "-select_streams", "v:0", "-read_intervals", "%+#1",
		"-show_entries", "frame_side_data=side_data_type", "-of", "json", path,
	).Output()
	if err != nil {
		return DynamicHDR{}, err
	}
	dv, plus, err := frameDynamicHDR(out)
	if err != nil {
		return DynamicHDR{}, err
	}
	d.DolbyVision = d.DolbyVision || dv
	d.HDR10Plus = plus
	return d, nil
}

func frameDynamicHDR(out []byte) (dv, hdr10plus bool, err error) {
	var r struct {
		Frames []struct {
			SideData []struct {
				Type string `json:"side_data_type"`
			} `json:"side_data_list"`
		} `json:"frames"`
	}
	if err := json.Unmarshal(out, &r); err != nil {
		return false, false, fmt.Errorf("parse ffprobe frames: %w", err)
	}
	for _, f := range r.Frames {
		for _, d := range f.SideData {
			dv = dv || strings.HasPrefix(d.Type, "Dolby Vision")
			hdr10plus = hdr10plus || strings.Contains(d.Type, "HDR10+")
		}
	}
	return dv, hdr10plus, nil
}

func (m *mediaInfo) dolbyVision() bool {
	for _, d := range m.first("video").SideData {
		if d.Type == "DOVI configuration record" {
			return true
		}
	}
	return false
}

// ProbeVideoCodec returns the codec_name of the first video stream (e.g.
// "hevc", "h264", "av1", "vp9"), used to smart-skip files already in the target
// codec. Errors propagate so callers can choose not to skip on probe failure.
func ProbeVideoCodec(ctx context.Context, path string) (string, error) {
	m, err := probe(ctx, path)
	if err != nil {
		return "", err
	}
	return m.first("video").Codec, nil
}

// videoStartOffset returns where the primary video stream starts relative to
// the container start (0 when unknown or negative).
func (m *mediaInfo) videoStartOffset() time.Duration {
	v := m.first("video").StartTime
	if v == "" {
		return 0
	}
	return max(0, v.duration()-m.Format.StartTime.duration())
}

// FileAttrs carries per-file attributes used by the smelt match command and
// the per-file hardware-decode decision (codec × profile × pix_fmt is the
// decode-probe cache key; BitDepth drives nv12/p010 and main10 selection).
type FileAttrs struct {
	VideoCodec string
	AudioCodec string
	Profile    string // video profile as ffprobe reports it (e.g. "Main 10", "High")
	PixFmt     string // video pixel format (e.g. yuv420p, yuv420p10le)
	BitDepth   int    // bits per component derived from PixFmt (8 when unsuffixed)
	Height     int64
	Width      int64
	BitRate    int64 // kbps, overall container bitrate
	DurationS  float64
}

// ProbeAttrs queries a file for the attributes used by smelt match and the
// hardware-decode decision.
func ProbeAttrs(ctx context.Context, path string) (*FileAttrs, error) {
	m, err := probe(ctx, path)
	if err != nil {
		return nil, err
	}
	return m.attrs(), nil
}

func (m *mediaInfo) attrs() *FileAttrs {
	v := m.first("video")
	bitRate, _ := strconv.ParseInt(m.Format.BitRate, 10, 64)
	return &FileAttrs{
		VideoCodec: v.Codec,
		AudioCodec: m.first("audio").Codec,
		Profile:    v.Profile,
		PixFmt:     v.PixFmt,
		BitDepth:   bitDepthFromPixFmt(v.PixFmt),
		Height:     v.Height,
		Width:      v.Width,
		BitRate:    bitRate / 1000,
		DurationS:  m.Format.Duration.float(),
	}
}

// pixFmtDepthRe captures the bit-depth suffix ffmpeg pixel formats carry
// directly before their endianness marker (yuv420p10le → 10, p016le → 16).
var pixFmtDepthRe = regexp.MustCompile(`(\d{1,2})(le|be)$`)

// bitDepthFromPixFmt derives bits per component from a pixel format name.
// Formats without a depth+endianness suffix (yuv420p, nv12, …) are 8-bit.
func bitDepthFromPixFmt(pixFmt string) int {
	if pixFmt == "" {
		return 0
	}
	if m := pixFmtDepthRe.FindStringSubmatch(pixFmt); m != nil {
		d, _ := strconv.Atoi(m[1])
		return d
	}
	return 8
}

// Tracks holds the normalized language of each audio and subtitle stream, in
// stream order. Untagged streams have an empty language.
type Tracks struct {
	Audio, Subs []string
}

// ProbeTracks reads the languages of path's audio and subtitle streams.
func ProbeTracks(ctx context.Context, path string) (*Tracks, error) {
	m, err := probe(ctx, path)
	if err != nil {
		return nil, err
	}
	return m.tracks(), nil
}

func (m *mediaInfo) tracks() *Tracks {
	t := &Tracks{}
	for _, s := range m.Streams {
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
	return t
}
