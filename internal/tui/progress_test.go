package tui

import (
	"strings"
	"testing"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/Raina-Hardik/smelt/internal/scanner"
	"github.com/charmbracelet/x/ansi"
)

func TestActiveFileNamesKeepWholeCharactersAndAlign(t *testing.T) {
	width := 0
	for _, name := range []string{"short.mkv", "a very long latin file name that must be cut.mkv", "進撃の巨人 第1話 二千年後の君へx.mkv"} {
		row := renderActiveFile(fileItem{file: scanner.MediaFile{Path: "/m/" + name}, prog: newProgressBar()})
		if !utf8.ValidString(row) {
			t.Errorf("%s: invalid UTF-8", name)
		}
		if w := lipgloss.Width(row); width != 0 && w != width || lipgloss.Height(row) != 1 {
			t.Errorf("%s: %d cells wide, %d lines; want %d and 1", name, w, lipgloss.Height(row), width)
		} else {
			width = w
		}
	}
}

func TestActiveFileShowsPercentOnce(t *testing.T) {
	row := renderActiveFile(fileItem{file: scanner.MediaFile{Path: "/m/a.mkv"}, percent: 0.42, prog: newProgressBar()})
	if n := strings.Count(ansi.Strip(row), "%"); n != 1 {
		t.Errorf("percent shown %d times in %q", n, ansi.Strip(row))
	}
}
