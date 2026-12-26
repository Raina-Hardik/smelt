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
