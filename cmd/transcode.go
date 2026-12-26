package cmd

import (
	"fmt"

	"github.com/Raina-Hardik/smelt/internal/config"
	"github.com/Raina-Hardik/smelt/internal/ffmpeg"
	"github.com/Raina-Hardik/smelt/internal/scanner"
	"github.com/Raina-Hardik/smelt/internal/worker"
	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var transcodeCmd = &cobra.Command{
	Use:   "transcode",
	Short: "Transcode media files in a directory",
	Long: `Scan a source directory for media files matching the given extensions and
transcode each file using ffmpeg with the configured codec, CRF, and preset.
Jobs run in parallel up to --workers, with progress reported via zerolog.`,
	Example: `  smelt transcode --src /mnt/media --ext mkv,mp4 --codec h265 --workers 8
  smelt transcode --src /mnt/media --dry-run
  smelt transcode --src /mnt/media --inplace --codec copy --audio-lang eng --sub-lang eng
  smelt transcode --src /mnt/media --inplace --codec h264 --crf 22 --preset fast
  smelt transcode --src /mnt/media --profile web
  smelt transcode --src /mnt/media --output-dir /mnt/transcoded`,
	RunE: runTranscode,
}

func init() {
	addTranscodeFlags(transcodeCmd)
	transcodeCmd.Flags().Bool(
		"dry-run", false,
		"print transcode plan without executing anything",
	)
	transcodeCmd.PreRunE = bindTranscodeFlags

	rootCmd.AddCommand(transcodeCmd)
}

func runTranscode(cmd *cobra.Command, args []string) error {
	if err := ffmpeg.CheckDeps(); err != nil {
		return err
	}
	cfg := config.Load()
	if err := cfg.Validate(); err != nil {
		return exitErr(2, err)
	}
	configureLogger(cfg.LogLevel, cfg.LogFormat)

	database, err := openDB()
	if err != nil {
		return fmt.Errorf("open history db: %w", err)
	}
	if database != nil {
		defer func() { _ = database.Close() }()
	}

	files, err := scanner.Scan(cfg.Src, cfg.Ext)
	if err != nil {
		return fmt.Errorf("scan %s: %w", cfg.Src, err)
	}
	if len(files) == 0 {
		log.Warn().Str("src", cfg.Src).Strs("ext", cfg.Ext).Msg("no matching files")
		return nil
	}

	files, skipped, blocked := worker.Plan(cmd.Context(), files, cfg, database)
	if skipped > 0 {
		log.Info().Int("skipped", skipped).Msg("skipped up-to-date files (use --force to re-transcode)")
	}
	if blocked > 0 {
		log.Warn().Int("blocked", blocked).Msg("blocked Dolby Vision source(s); re-run with --i-know-this-drops-hdr to transcode them anyway")
	}
	if len(files) == 0 {
		log.Info().Msg("nothing to transcode; all outputs already exist")
		return nil
	}

	if ok, err := confirmInplace(cfg, len(files)); err != nil {
		return err
	} else if !ok {
		log.Info().Msg("aborted")
		return nil
	}

	if cfg.DryRun {
		enc, backend := ffmpeg.ResolveEncoder(cmd.Context(), cfg.Codec, cfg.HWAccel)
		worker.LogResourceProfile(enc, backend, cfg.DecodeThreads, cfg.HWDecode)
		for _, f := range files {
			log.Info().
				Str("src", f.Path).
				Str("dst", worker.OutputPath(f, cfg)).
				Str("codec", cfg.Codec).
				Int("crf", cfg.CRF).
				Msg("plan")
		}
		log.Info().Int("files", len(files)).Msg("dry-run complete; nothing written")
		return nil
	}

	runID := cfg.RunID
	if runID != "" && database != nil {
		paths := make([]string, len(files))
		for i, f := range files {
			paths[i] = f.Path
		}
		if err := database.StartRun(runID, "", len(files)); err != nil {
			log.Warn().Err(err).Msg("db: could not register run")
			runID = ""
		} else if err := database.AddJobs(runID, paths); err != nil {
			log.Warn().Err(err).Msg("db: could not register jobs")
		}
	}

	pool := worker.New(cfg, database)
	if runID != "" && database != nil {
		var done tally
		pool.RunTracked(cmd.Context(), files, runID,
			nil,
			done.add,
		)
		okN, failedN, keptN := done.counts()
		_ = database.FinishRun(runID, okN, failedN, skipped+keptN)
		if failedN == len(files) {
			return exitErr(4, fmt.Errorf("%d file(s) failed to transcode", failedN))
		}
		if failedN > 0 {
			return exitErr(3, fmt.Errorf("%d file(s) failed to transcode", failedN))
		}
		return nil
	}

	if err := pool.Run(cmd.Context(), files); err != nil {
		return exitErr(3, err)
	}
	return nil
}

// addTranscodeFlags registers the flags shared between transcode and tui.
func addTranscodeFlags(cmd *cobra.Command) {
	cmd.Flags().String(
		"src", ".",
		"source directory to scan",
	)
	cmd.Flags().StringSlice(
		"ext", []string{"mkv", "mp4", "avi"},
		"file extensions to match",
	)
	cmd.Flags().String(
		"codec", "h265",
		"target video codec: h264|h265|av1|vp9, or copy to leave the video untouched and only change tracks, audio or container; files that would not change are skipped",
	)
	cmd.Flags().Int(
		"crf", 23,
		"constant rate factor 0-51; lower = higher quality",
	)
	cmd.Flags().String(
		"preset", "medium",
		"encoding preset; normalized into the chosen encoder's namespace (e.g. x264 'superfast' → nvenc 'fast')",
	)
	cmd.Flags().String(
		"hwaccel", "auto",
		"hardware acceleration: auto|none|nvenc|qsv|vaapi|amf|videotoolbox",
	)
	cmd.Flags().String(
		"hwdecode", "auto",
		"hardware decode: auto|off; auto decodes on the hardware encoder's device when a per-file probe confirms the source is decodable there, else software (a hardware-decode failure retries that file once with software decode); off forces software decode",
	)
	cmd.Flags().String(
		"audio-codec", "copy",
		"audio codec: copy|aac|opus|mp3|ac3|flac (copy = passthrough, no re-encode)",
	)
	cmd.Flags().String(
		"audio-bitrate", "",
		"audio bitrate when re-encoding, e.g. 192k (ignored when --audio-codec=copy)",
	)
	cmd.Flags().Int(
		"workers", 0,
		"maximum parallel transcode jobs; 0 = runtime.NumCPU()",
	)
	cmd.Flags().Bool(
		"inplace", false,
		"replace original after transcode; files already in the target codec are skipped (use --force to re-encode)",
	)
	cmd.Flags().Bool(
		"skip-hardlinked", false,
		"with --inplace, skip files that are hardlinked elsewhere (transcoding would break the link and double disk usage)",
	)
	cmd.Flags().StringArray(
		"skip-source-codec", nil,
		"skip files whose current video codec matches; repeatable (e.g. --skip-source-codec av1 to never downgrade AV1 files)",
	)
	cmd.Flags().Bool(
		"force", false,
		"re-transcode even if the output file already exists",
	)
	cmd.Flags().String(
		"output-dir", "",
		"write output files to this directory instead of alongside source",
	)
	cmd.Flags().String(
		"suffix", ".smelt",
		"filename suffix for outputs written alongside the source",
	)
	cmd.Flags().String(
		"to", "",
		"target container/format for outputs: mp4|mkv|webm|... (default: keep source container)",
	)
	cmd.Flags().String(
		"profile", "",
		"named profile: a preconfigured flag set (codec, crf, preset, audio, container, extra ffmpeg args). Built-ins: web, web-hevc, archive, av1, mobile; config.yaml profiles override same-named built-ins. Explicit flags still win. See 'smelt profiles'",
	)
	_ = cmd.RegisterFlagCompletionFunc("profile",
		func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
			return config.ProfileNames(), cobra.ShellCompDirectiveNoFileComp
		})
	cmd.Flags().StringArray(
		"ffmpeg-arg", nil,
		"raw ffmpeg argument passed through verbatim; repeatable (e.g. --ffmpeg-arg=-vf --ffmpeg-arg=scale=1280:-2)",
	)
	cmd.Flags().String(
		"subs", "copy",
		"subtitle stream handling: copy (preserve all subtitle tracks) | drop (strip all subtitles)",
	)
	cmd.Flags().StringSlice(
		"audio-lang", nil,
		"keep only audio tracks in these languages, e.g. eng,jpn; untagged tracks are kept, and all audio is kept if none matches (default: keep all)",
	)
	cmd.Flags().StringSlice(
		"sub-lang", nil,
		"keep only subtitle tracks in these languages, e.g. eng; untagged tracks are kept (default: keep all)",
	)
	cmd.Flags().Int(
		"max-height", 0,
		"downscale video taller than this many pixels to this height, keeping the aspect ratio (e.g. 1080); shorter video is never enlarged. With --inplace, taller files are re-encoded even if already in the target codec (0 = keep the source size)",
	)
	cmd.Flags().Bool(
		"only-if-smaller", false,
		"keep a new file only if it is smaller than its original; otherwise discard it, leave the original untouched, and do not try that file again (use --force to retry)",
	)
	cmd.Flags().Int(
		"decode-threads", 0,
		"cap ffmpeg's decoder thread count (0 = ffmpeg default); unlike --ffmpeg-arg this lands before -i, so it constrains the decode side, not just the encoder; omitted while hardware decode is active, still applied on every software-decode path",
	)
	cmd.Flags().Duration(
		"chunk-duration", 0,
		"split each source into time ranges of about this length (e.g. 10m), encoding each in its own ffmpeg process; bounds how long any one process runs on thermally limited hardware (0 = off, minimum 10s). Needs roughly the output's size in extra free space next to it while a file is in flight",
	)
	cmd.Flags().Duration(
		"chunk-cooldown", 0,
		"pause between consecutive segments when --chunk-duration is set (e.g. 30s), letting the hardware cool down",
	)
	cmd.Flags().String(
		"max-temp", "off",
		"keep the CPU and GPU at or below this temperature in °C (50-95): encoding starts gently, speeds up while there is headroom and slows down at the limit; auto picks a limit for this hardware, at most 75. Linux only, and an error where no sensor can be read",
	)
	cmd.Flags().Bool(
		"i-know-this-drops-hdr", false,
		"required to transcode a source with a detected Dolby Vision stream; smelt drops the DV RPU layer on re-encode with no passthrough support yet, so this flag is an explicit acknowledgement rather than a silent quality loss",
	)
}

// bindTranscodeFlags binds the invoked command's flags to viper at run time.
// It must run in PreRunE (not init) because transcode and tui share the same
// flag set: binding at init would let whichever command registers last win the
// global viper key, so a flag set on the other command would be silently ignored.
func bindTranscodeFlags(cmd *cobra.Command, _ []string) error {
	binds := []struct{ key, flag string }{
		{"transcode.src", "src"},
		{"transcode.ext", "ext"},
		{"transcode.codec", "codec"},
		{"transcode.crf", "crf"},
		{"transcode.preset", "preset"},
		{"transcode.hwaccel", "hwaccel"},
		{"transcode.hwdecode", "hwdecode"},
		{"transcode.audio_codec", "audio-codec"},
		{"transcode.audio_bitrate", "audio-bitrate"},
		{"smelt.workers", "workers"},
		{"transcode.inplace", "inplace"},
		{"transcode.skip_hardlinked", "skip-hardlinked"},
		{"transcode.skip_source_codecs", "skip-source-codec"},
		{"transcode.force", "force"},
		{"transcode.output_dir", "output-dir"},
		{"transcode.suffix", "suffix"},
		{"transcode.to", "to"},
		{"transcode.profile", "profile"},
		{"transcode.ffmpeg_args", "ffmpeg-arg"},
		{"transcode.subs", "subs"},
		{"transcode.audio_lang", "audio-lang"},
		{"transcode.sub_lang", "sub-lang"},
		{"transcode.max_height", "max-height"},
		{"transcode.only_if_smaller", "only-if-smaller"},
		{"transcode.decode_threads", "decode-threads"},
		{"transcode.chunk_duration", "chunk-duration"},
		{"transcode.chunk_cooldown", "chunk-cooldown"},
		{"transcode.max_temp", "max-temp"},
		{"transcode.allow_hdr_loss", "i-know-this-drops-hdr"},
		{"transcode.dry_run", "dry-run"}, // transcode only; skipped where absent
	}
	for _, b := range binds {
		if f := cmd.Flags().Lookup(b.flag); f != nil {
			if err := viper.BindPFlag(b.key, f); err != nil {
				return err
			}
		}
	}
	return nil
}
