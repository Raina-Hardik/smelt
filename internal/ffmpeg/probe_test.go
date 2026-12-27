package ffmpeg

import (
	"testing"
	"time"
)

func TestFrameDynamicHDR(t *testing.T) {
	for _, c := range []struct {
		json     string
		dv, plus bool
	}{
		{`{"frames":[{"side_data_list":[{"side_data_type":"Mastering display metadata"},{"side_data_type":"Dolby Vision RPU Data"}]}]}`, true, false},
		{`{"frames":[{"side_data_list":[{"side_data_type":"Dolby Vision Metadata"}]}]}`, true, false},
		{`{"frames":[{"side_data_list":[{"side_data_type":"HDR Dynamic Metadata SMPTE2094-40 (HDR10+)"}]}]}`, false, true},
		{`{"frames":[{"side_data_list":[{"side_data_type":"Dolby Vision RPU Data"},{"side_data_type":"HDR Dynamic Metadata SMPTE2094-40 (HDR10+)"}]}]}`, true, true},
		{`{"frames":[{"side_data_list":[{"side_data_type":"Mastering display metadata"}]}]}`, false, false},
		{`{"frames":[]}`, false, false},
	} {
		dv, plus, err := frameDynamicHDR([]byte(c.json))
		if err != nil || dv != c.dv || plus != c.plus {
			t.Errorf("frameDynamicHDR(%s) = %v, %v, %v; want %v, %v", c.json, dv, plus, err, c.dv, c.plus)
		}
	}
}

func TestProbeReport(t *testing.T) {
	m, err := parseProbe([]byte(`{
		"programs": [],
		"streams": [
			{"codec_name":"aac","profile":"LC","codec_type":"audio","start_time":"0.000000","tags":{"language":"eng"}},
			{"codec_name":"hevc","profile":"Main 10","codec_type":"video","width":3840,"height":2160,"pix_fmt":"yuv420p10le",
			 "side_data_list":[{"side_data_type":"DOVI configuration record"}]},
			{"codec_name":"mjpeg","codec_type":"video","width":600,"height":900,"pix_fmt":"yuvj444p"},
			{"codec_type":"data"}
		],
		"format": {"duration":"4242.500000","bit_rate":"15000000"}}`))
	if err != nil {
		t.Fatal(err)
	}
	want := FileAttrs{VideoCodec: "hevc", AudioCodec: "aac", Profile: "Main 10", PixFmt: "yuv420p10le", BitDepth: 10,
		Height: 2160, Width: 3840, BitRate: 15000, DurationS: 4242.5}
	if got := *m.attrs(); got != want {
		t.Errorf("attrs = %+v\n want  %+v", got, want)
	}
	if !m.dolbyVision() {
		t.Error("the Dolby Vision record was missed")
	}
	if d := m.Format.Duration.duration(); d != 4242500*time.Millisecond {
		t.Errorf("duration = %v", d)
	}
}

func TestProbeReportWithoutVideo(t *testing.T) {
	m, err := parseProbe([]byte(`{"streams":[{"codec_name":"mp3","codec_type":"audio"}],"format":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := *m.attrs(); got != (FileAttrs{AudioCodec: "mp3"}) {
		t.Errorf("attrs = %+v", got)
	}
	if m.first("video").Type != "" || m.dolbyVision() {
		t.Error("found a video stream in an audio file")
	}
	if _, err := parseProbe([]byte("not json")); err == nil {
		t.Error("garbage was accepted")
	}
}
