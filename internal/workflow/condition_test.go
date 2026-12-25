package workflow

import "testing"

func TestParseSize(t *testing.T) {
	for in, want := range map[string]int64{"0": 0, "1024": 1024, "700MB": 700e6, "5gb": 5e9, "1.5GiB": 3 << 29, "12B": 12} {
		if got, err := ParseSize(in); err != nil || got != want {
			t.Errorf("ParseSize(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "GB", "-1GB", "5 GB", "big", "NaN", "Inf", "1e30TB"} {
		if got, err := ParseSize(bad); err == nil {
			t.Errorf("ParseSize(%q) = %d, want an error", bad, got)
		}
	}
}

func TestRuleValueValidation(t *testing.T) {
	for _, ok := range []string{
		"when size gt 5GB do skip", "when hdr ne sdr do skip", "when depth eq 10 do skip",
		"when audio-lang eq jpn and sub-lang ne en do transcode --audio-lang eng,jpn",
	} {
		r, err := ParseRule(ok)
		if err != nil {
			t.Errorf("%s: %v", ok, err)
			continue
		}
		if err := ValidateProgramInput("n", "", "/src", []string{"mkv"}, []Rule{r}); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"when size gt big do skip", "when size eq 5GB do skip", "when hdr eq yes do skip",
		"when audio-lang eq english do skip", "when height gt tall do skip", "when duration gt long do skip",
	} {
		if _, err := ParseRule(bad); err == nil {
			t.Errorf("%s: should be rejected", bad)
		}
	}
}
