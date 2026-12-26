package cmd

import (
	"testing"

	"github.com/Raina-Hardik/smelt/internal/ffmpeg"
	"github.com/spf13/cobra"
)

func TestMatchChecksEveryRepeatedCondition(t *testing.T) {
	notModern := []string{"--codec-ne", "hevc", "--codec-ne", "av1"}
	tests := []struct {
		name  string
		codec string
		args  []string
		want  bool
	}{
		{"neither", "h264", notModern, true},
		{"first value", "hevc", notModern, false},
		{"last value", "av1", notModern, false},
		{"mixed with a single flag", "h264", append([]string{"--height-gt", "2000"}, notModern...), false},
		{"numbers", "h264", []string{"--height-gt", "2000", "--height-gt", "10"}, false},
		{"no conditions", "h264", nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &cobra.Command{}
			registerMatchFlags(c)
			if err := c.ParseFlags(tt.args); err != nil {
				t.Fatal(err)
			}
			got, err := evalConditions(c, &ffmpeg.FileAttrs{VideoCodec: tt.codec, Height: 1080}, "a.mkv")
			if err != nil || got != tt.want {
				t.Errorf("got %v, %v; want %v", got, err, tt.want)
			}
		})
	}

	c := &cobra.Command{}
	registerMatchFlags(c)
	if c.ParseFlags([]string{"--height-gt", "tall"}) == nil {
		t.Error("a bad number was accepted")
	}
}
