package ffmpeg

import (
	"testing"
	"time"
)

func TestParseHealth(t *testing.T) {
	for _, tc := range []struct {
		name, out, codec string
		video            bool
	}{
		{"video only", "codec_name=h264\ncodec_type=video\nduration=4.000000\n", "h264", true},
		{"video then audio", "codec_name=h264\ncodec_type=video\ncodec_name=aac\ncodec_type=audio\nduration=4.000000\n", "h264", true},
		{"audio then video", "codec_name=aac\ncodec_type=audio\ncodec_name=hevc\ncodec_type=video\nduration=4.000000\n", "hevc", true},
		{"unnamed data stream", "codec_type=data\ncodec_name=h264\ncodec_type=video\nduration=4.000000\n", "h264", true},
		{"audio only", "codec_name=aac\ncodec_type=audio\nduration=4.000000\n", "", false},
		{"CRLF", "codec_name=h264\r\ncodec_type=video\r\nduration=4.000000\r\n", "h264", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := parseHealth(tc.out)
			if h.HasVideo != tc.video || h.VideoCodec != tc.codec || h.Duration != 4*time.Second {
				t.Errorf("parseHealth = %+v, want video=%v codec=%q duration=4s", *h, tc.video, tc.codec)
			}
		})
	}
}
