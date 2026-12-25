package config

import (
	"strings"
	"testing"

	"github.com/spf13/viper"
)

func TestMaxHeightValidation(t *testing.T) {
	for _, tc := range []struct {
		height int
		args   []string
		ok     bool
	}{
		{0, []string{"-vf", "scale=-2:1080"}, true},
		{1080, nil, true},
		{1080, []string{"-movflags", "+faststart"}, true},
		{1080, []string{"-vf", "scale=-2:1080"}, false},
		{1081, nil, false},
		{100, nil, false},
		{-2, nil, false},
	} {
		c := Defaults()
		c.Codec = "h265"
		c.MaxHeight, c.ExtraArgs = tc.height, tc.args
		if err := c.Validate(); (err == nil) != tc.ok {
			t.Errorf("height %d, args %v: err = %v", tc.height, tc.args, err)
		}
	}
}

func TestMobileProfileDownscale(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Reset()
	viper.Set("transcode.profile", "mobile")
	if c := Load(); c.MaxHeight != 720 {
		t.Errorf("mobile max height = %d, want 720", c.MaxHeight)
	}
	// A config.yaml override written before max_height existed keeps working.
	viper.Reset()
	viper.Set("transcode.profile", "mobile")
	viper.Set("profiles.mobile.extra_args", []string{"-vf", "scale=1280:-2"})
	c := Load()
	if c.MaxHeight != 0 {
		t.Errorf("max height = %d, want 0 when the profile brings its own filter", c.MaxHeight)
	}
	c.Codec, c.CRF = "h264", 26
	if err := c.Validate(); err != nil && strings.Contains(err.Error(), "max-height") {
		t.Error(err)
	}
}
