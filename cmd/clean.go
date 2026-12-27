package cmd

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/Raina-Hardik/smelt/internal/config"
	"github.com/Raina-Hardik/smelt/internal/ffmpeg"
	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

const (
	transientStem = ".transcoded"
	// A chunk work directory (<name>.transcoded.<ext>.chunks) is only deleted
	// when it carries ffmpeg.ChunkMarker, proving smelt created it.
	chunkDirSuffix = ffmpeg.ChunkDirSuffix
	chunkMarker    = ffmpeg.ChunkMarker
)

// workDirMarkers maps each kind of work directory smelt leaves next to a
// transient file to the marker proving smelt made it.
var workDirMarkers = map[string]string{
	chunkDirSuffix:             chunkMarker,
	ffmpeg.DynamicHDRDirSuffix: ffmpeg.DynamicHDRMarker,
}

var cleanCmd = &cobra.Command{
	Use:   "clean",
	Short: "Remove leftover .transcoded partial artifacts from interrupted runs",
	Long: `Remove leftover .transcoded partial artifacts from interrupted transcode runs.

When smelt is killed mid-encode (SIGKILL, power loss, OOM) the transient
working file (<name>.transcoded<ext>) is not cleaned up, nor are the work
directories next to it, identified by a marker file inside: the segments
--chunk-duration creates (<name>.transcoded.<ext>.chunks) and the scratch
files --keep-dynamic-hdr uses (<name>.transcoded.<ext>.hdr). This command
scans --src for those and deletes them. Use --dry-run first to preview.`,
	Example: `  smelt clean --src /mnt/media --dry-run
  smelt clean --src /mnt/media
  smelt clean --src /mnt/media --ext mkv`,
	RunE: runClean,
}

func init() {
	cleanCmd.Flags().String(
		"src", ".",
		"source directory to scan",
	)
	cleanCmd.Flags().StringSlice(
		"ext", []string{"mkv", "mp4", "avi"},
		"file extensions to scan",
	)
	cleanCmd.Flags().Bool(
		"dry-run", false,
		"print files that would be removed without deleting anything",
	)
	rootCmd.AddCommand(cleanCmd)
}

func runClean(cmd *cobra.Command, _ []string) error {
	cfg := config.Load()
	src, exts := cfg.Src, cfg.Ext
	dryRun := viper.GetBool("clean.dry_run")

	extSet := make(map[string]struct{}, len(exts))
	for _, e := range exts {
		extSet["."+strings.ToLower(strings.TrimPrefix(e, "."))] = struct{}{}
	}

	var found []string
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if path == src {
				return err
			}
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if d.IsDir() {
			for suffix, marker := range workDirMarkers {
				if strings.HasSuffix(d.Name(), suffix) {
					if _, err := os.Stat(filepath.Join(path, marker)); err == nil {
						found = append(found, path)
						return filepath.SkipDir
					}
				}
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(path))
		if _, ok := extSet[ext]; !ok {
			return nil
		}
		stem := strings.TrimSuffix(filepath.Base(path), ext)
		if strings.HasSuffix(stem, transientStem) {
			found = append(found, path)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("scan %s: %w", src, err)
	}

	if len(found) == 0 {
		log.Info().Str("src", src).Msg("no orphaned artifacts found")
		return nil
	}

	if dryRun {
		for _, p := range found {
			log.Info().Str("file", p).Msg("would remove")
		}
		log.Info().Int("files", len(found)).Msg("dry-run complete; nothing deleted")
		return nil
	}

	if !viper.GetBool("smelt.assume_yes") {
		prompt := fmt.Sprintf("Found %d artifact(s) to remove. Proceed? [y/N] ", len(found))
		if ok, err := promptYesNo(cmd.InOrStdin(), cmd.ErrOrStderr(), prompt); err != nil {
			return fmt.Errorf("reading confirmation: %w", err)
		} else if !ok {
			log.Info().Msg("aborted")
			return nil
		}
	}

	var failed int
	for _, p := range found {
		if err := os.RemoveAll(p); err != nil {
			log.Error().Err(err).Str("file", p).Msg("failed to remove")
			failed++
			continue
		}
		log.Info().Str("file", p).Msg("removed")
	}
	log.Info().Int("removed", len(found)-failed).Int("failed", failed).Msg("clean complete")
	if failed > 0 {
		return fmt.Errorf("%d file(s) could not be removed", failed)
	}
	return nil
}
