package ffmpeg

import (
	"reflect"
	"testing"
)

func TestNormalizeLang(t *testing.T) {
	for in, want := range map[string]string{
		"en": "eng", "ENG": "eng", "en-US": "eng", "ger": "deu", "deu": "deu", "de": "deu", "fre": "fra", "ja": "jpn", "chi": "zho",
	} {
		if got, err := NormalizeLang(in); err != nil || got != want {
			t.Errorf("NormalizeLang(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "xx", "english", "$(id)"} {
		if got, err := NormalizeLang(bad); err == nil {
			t.Errorf("NormalizeLang(%q) = %q, want an error", bad, got)
		}
	}
}

func TestParseAndSelectTracks(t *testing.T) {
	m, err := parseProbe([]byte(`{"streams":[
		{"codec_type":"video"},
		{"codec_type":"audio","tags":{"language":"jpn"}},
		{"codec_type":"audio","tags":{"LANGUAGE":"en"}},
		{"codec_type":"audio","tags":{"language":"und"}},
		{"codec_type":"subtitle","tags":{"language":"ger"}},
		{"codec_type":"subtitle"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	tr := m.tracks()
	if !reflect.DeepEqual(tr, &Tracks{Audio: []string{"jpn", "eng", ""}, Subs: []string{"deu", ""}}) {
		t.Fatalf("tracks = %+v", tr)
	}
	for _, tc := range []struct {
		langs   []string
		keep    []int
		matched bool
	}{
		{[]string{"eng"}, []int{1, 2}, true},
		{[]string{"eng", "ja"}, []int{0, 1, 2}, true},
		{[]string{"fre"}, []int{2}, false},
	} {
		keep, matched := SelectTracks(tr.Audio, tc.langs)
		if !reflect.DeepEqual(keep, tc.keep) || matched != tc.matched {
			t.Errorf("SelectTracks(%v) = %v, %v; want %v, %v", tc.langs, keep, matched, tc.keep, tc.matched)
		}
	}
	if !HasLang(tr.Subs, "de") || HasLang(tr.Audio, "de") {
		t.Error("HasLang should compare normalized codes")
	}
}

func TestStreamMapArgsTrackSelection(t *testing.T) {
	for _, tc := range []struct {
		name string
		spec EncodeSpec
		want []string
	}{
		{"default keeps everything", EncodeSpec{}, []string{"-map", "0:v:0", "-map", "0:a?", "-map", "0:s?", "-c:s", "copy"}},
		{"selected", EncodeSpec{AudioTracks: []int{1}, SubTracks: []int{0, 2}}, []string{"-map", "0:v:0", "-map", "0:a:1?", "-map", "0:s:0?", "-map", "0:s:2?", "-c:s", "copy"}},
		{"no subtitles left", EncodeSpec{SubTracks: []int{}}, []string{"-map", "0:v:0", "-map", "0:a?", "-c:s", "copy"}},
	} {
		if got := streamMapArgs(tc.spec); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}
