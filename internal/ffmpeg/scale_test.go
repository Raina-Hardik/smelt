package ffmpeg

import (
	"reflect"
	"testing"
)

func TestQSVDownscaleUsesExplicitWidth(t *testing.T) {
	got := videoFilterArgs(EncodeSpec{Backend: "qsv", DecodeBackend: "qsv", ScaleWidth: 2582, ScaleHeight: 1080})
	if want := []string{"-vf", "scale_qsv=w=2582:h=1080"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestParseAttrsIgnoresCoverArtSize(t *testing.T) {
	a := parseAttrs("codec_name=hevc\ncodec_type=video\nwidth=1920\nheight=1080\ncodec_name=mjpeg\ncodec_type=video\nwidth=600\nheight=882\n")
	if a.Width != 1920 || a.Height != 1080 {
		t.Errorf("size = %dx%d, want 1920x1080", a.Width, a.Height)
	}
}
