package tui

import (
	"fmt"
	"path/filepath"
	"time"

	"charm.land/bubbles/v2/progress"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	progressBarWidth = 38
	nameWidth        = 30 // terminal cells
)

func newProgressBar() progress.Model {
	return progress.New(
		progress.WithDefaultBlend(),
		progress.WithoutPercentage(),
		progress.WithWidth(progressBarWidth),
	)
}

// renderActiveFile renders a single active file's label + progress bar inline.
func renderActiveFile(fi fileItem) string {
	name := filepath.Base(fi.file.Path)
	if over := ansi.StringWidth(name) - nameWidth; over > 0 {
		name = ansi.TruncateLeft(name, over+1, "…")
	}
	label := theme.FileLabel.Width(nameWidth + 1).Render(name)
	pct := theme.StatusAct.Render(fmt.Sprintf("%3.0f%%", fi.percent*100))
	eta := theme.StatusPend.Render(fmt.Sprintf(" eta %s", formatETA(fi.eta)))
	return lipgloss.JoinHorizontal(lipgloss.Top, label, fi.prog.View(), " ", pct, eta)
}

// formatETA renders a remaining-time estimate as "12s" / "3m12s" / "1h05m", or
// "--" while ffmpeg hasn't reported a speed yet (e.g. the first few frames).
func formatETA(d time.Duration) string {
	if d <= 0 {
		return "--"
	}
	d = d.Round(time.Second)
	h := d / time.Hour
	d -= h * time.Hour
	m := d / time.Minute
	d -= m * time.Minute
	s := d / time.Second
	switch {
	case h > 0:
		return fmt.Sprintf("%dh%02dm", h, m)
	case m > 0:
		return fmt.Sprintf("%dm%02ds", m, s)
	default:
		return fmt.Sprintf("%ds", s)
	}
}
