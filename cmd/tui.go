package cmd

import (
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Raina-Hardik/smelt/internal/config"
	"github.com/Raina-Hardik/smelt/internal/ffmpeg"
	"github.com/Raina-Hardik/smelt/internal/tui"
	"github.com/spf13/cobra"
)

var tuiCmd = &cobra.Command{
	Use:   "tui",
	Short: "Launch the interactive transcoding TUI",
	Long: `Launch the interactive transcoding TUI. Opens instantly; scans the source
directory and builds the transcode plan in the background while showing a
"Scanning…" state. Once ready, an editable configure screen appears — adjust
codec, CRF, preset, hwaccel, hwdecode, workers, decode-thread cap, audio
codec/bitrate, subtitle mode, and inplace, and see the concrete encoder that
--hwaccel resolves to plus a live decode row and resource-profile warning.
Press enter to start (or, with inplace on, confirm first); jobs then run in
parallel with live progress, worker status, and logs. Press q or Ctrl+C to
cancel running jobs cleanly and quit.`,
	RunE: runTUI,
}

func init() {
	addTranscodeFlags(tuiCmd)
	rootCmd.AddCommand(tuiCmd)
}

func runTUI(cmd *cobra.Command, args []string) error {
	if err := ffmpeg.CheckDeps(); err != nil {
		return err
	}
	cfg := config.Load()
	if err := cfg.Validate(); err != nil {
		return err
	}

	database, err := openDB()
	if err != nil {
		return fmt.Errorf("open history db: %w", err)
	}
	if database != nil {
		defer func() { _ = database.Close() }()
	}

	model := tui.New(cfg, cmd.Context(), database)
	prog := tea.NewProgram(model, tea.WithContext(cmd.Context()))
	final, err := prog.Run()
	if m, ok := final.(tui.Model); ok {
		model = m
	}
	model.Close(10 * time.Second)
	return err
}
