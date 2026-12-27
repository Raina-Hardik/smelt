package worker

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Raina-Hardik/smelt/internal/config"
	"github.com/Raina-Hardik/smelt/internal/db"
	"github.com/Raina-Hardik/smelt/internal/ffmpeg"
	"github.com/Raina-Hardik/smelt/internal/scanner"
	"github.com/Raina-Hardik/smelt/internal/thermal"
	"github.com/rs/zerolog/log"
	"golang.org/x/sync/semaphore"
)

// lookPath is exec.LookPath, indirected so tests can force either branch of
// GovernorHint without depending on what's actually installed on the runner.
var lookPath = exec.LookPath

// ffmpeg entry points, indirected so the per-file decode decision and the
// retry-once path are testable without spawning ffmpeg/ffprobe.
var (
	ffmpegRun         = ffmpeg.Run
	reinject          = ffmpeg.Reinject
	probeDynamicHDR   = ffmpeg.ProbeDynamicHDR
	probeAttrs        = ffmpeg.ProbeAttrs
	probeHDR          = ffmpeg.ProbeHDR
	probeHealth       = ffmpeg.ProbeHealth
	probeDecode       = ffmpeg.ProbeDecode
	probeEncoder10Bit = ffmpeg.ProbeEncoder10Bit
)

type Pool struct {
	cfg         *config.Config
	db          *db.DB // nil when DB is disabled
	sem         *semaphore.Weighted
	gate        *gate
	resolveOnce sync.Once
	encoder     string // resolved once per run via resolveEncoder
	backend     string

	heatMu sync.Mutex
	heat   *thermal.Governor // built by the first encode that needs it

	tenBitWarn       sync.Once // once-per-run WARN when main10 encode is unavailable
	chunkArgsWarn    sync.Once // once-per-run WARN when --ffmpeg-arg values make chunking unsafe
	decodeMissLogged sync.Map  // shape → struct{}; debug-log the first decode-probe miss per shape
}

func New(cfg *config.Config, database *db.DB) *Pool {
	return &Pool{
		cfg:  cfg,
		db:   database,
		sem:  semaphore.NewWeighted(int64(cfg.Workers)),
		gate: newGate(),
	}
}

// TogglePause pauses or resumes dispatch and reports the new paused state.
// In-flight jobs are never interrupted; pausing only withholds new ones.
func (p *Pool) TogglePause() bool { return p.gate.toggle() }

// Paused reports whether dispatch is currently paused.
func (p *Pool) Paused() bool { return p.gate.paused() }

// resolveEncoder probes for the hardware encoder once (it spawns ffmpeg) and
// records the choice for all files in this run. Safe to call concurrently and
// repeatedly; only the first call probes, the rest see the cached result. It
// does not log — callers (CLI) log the choice; the TUI shows it on screen.
func (p *Pool) resolveEncoder(ctx context.Context) {
	p.resolveOnce.Do(func() {
		p.encoder, p.backend = ffmpeg.ResolveEncoder(ctx, p.cfg.Codec, p.cfg.HWAccel)
	})
}

// Resolve probes (once) and returns the concrete encoder and backend that this
// run will use. The TUI calls it before starting so the pre-flight screen can
// show e.g. "auto → hevc_nvenc" without re-probing when the pool runs.
func (p *Pool) Resolve(ctx context.Context) (encoder, backend string) {
	p.resolveEncoder(ctx)
	return p.encoder, p.backend
}

// ResourceProfile describes the decode/encode split for a resolved encoder
// choice, independent of how it's displayed (CLI log line, TUI row). With a
// hardware encoder on a decode-capable backend and hwdecode=auto, decode runs
// on the same device per file (DecodeHW); otherwise decode is software, and
// Warn is true whenever that software decode would run concurrently with a
// hardware encode block — the most thermally demanding combination. Shared by
// the CLI (LogResourceProfile) and the TUI's pre-flight screen so both
// surfaces agree.
type ResourceProfile struct {
	Encoder       string
	Backend       string // "" = software encode
	DecodeThreads int    // 0 = uncapped (ffmpeg default)
	HWDecode      string // resolved --hwdecode mode (auto|off)
	DecodeHW      bool   // hardware decode will be attempted per file
	Warn          bool
}

// BuildResourceProfile resolves the profile for a given encoder/backend/cap.
func BuildResourceProfile(encoder, backend string, decodeThreads int, hwdecode string) ResourceProfile {
	r := ResourceProfile{Encoder: encoder, Backend: backend, DecodeThreads: decodeThreads, HWDecode: hwdecode}
	r.DecodeHW = backend != "" && !strings.EqualFold(hwdecode, "off") && ffmpeg.HWDecodeCapable(backend)
	r.Warn = backend != "" && !r.DecodeHW
	return r
}

// DecodeLabel is a short human-readable summary of the decode side, e.g.
// "hw: vaapi (per-file, may fall back)", "software (capped at 4 threads)" or
// "software (uncapped)". The hardware wording stays honest: probes run per
// file at dispatch time, so individual files may still decode in software.
func (r ResourceProfile) DecodeLabel() string {
	if r.DecodeHW {
		return fmt.Sprintf("hw: %s (per-file, may fall back)", r.Backend)
	}
	if r.DecodeThreads > 0 {
		s := "thread"
		if r.DecodeThreads != 1 {
			s = "threads"
		}
		return fmt.Sprintf("software (capped at %d %s)", r.DecodeThreads, s)
	}
	return "software (uncapped)"
}

// GovernorHint suggests a concrete next step for the resource-profile
// warning. smelt itself has no OS dependency beyond ffmpeg/ffprobe, and that
// must hold for this hint too: not every Linux uses systemd (e.g. Void's
// runit), and this warning also fires on Windows and macOS builds. So the
// only suggestion made unconditionally is smelt's own cross-platform lever
// (--decode-threads / --workers); a systemd-run example is appended only
// when systemd-run is actually present on $PATH.
func (r ResourceProfile) GovernorHint() string {
	threads := r.DecodeThreads
	if threads <= 0 {
		threads = 2
	}
	hint := fmt.Sprintf("lower --decode-threads (try %d) and/or --workers", threads)
	if runtime.GOOS == "linux" {
		if _, err := lookPath("systemd-run"); err == nil {
			hint += fmt.Sprintf("; or wrap the run: systemd-run --scope -p CPUQuota=50%% --nice=10 smelt transcode --decode-threads %d --workers 1 ...", threads)
		}
	}
	// Lead with the applicable hardware-decode remedy: the whole warning
	// disappears if decode moves onto the encoder's device.
	if r.Backend != "" {
		switch {
		case strings.EqualFold(r.HWDecode, "off"):
			hint = "remove --hwdecode off; or " + hint
		case !ffmpeg.HWDecodeCapable(r.Backend):
			hint = fmt.Sprintf("hardware decode is not supported on %s this release; ", r.Backend) + hint
		}
	}
	return hint
}

// LogResourceProfile logs the decode/encode split for a resolved encoder
// choice. Nothing here caps the combined load when Warn is true; the warning
// exists so it's visible before ffmpeg starts, not discovered via a thermal
// shutdown. Call once per run, including on the --dry-run path.
func LogResourceProfile(encoder, backend string, decodeThreads int, hwdecode string) {
	if ffmpeg.IsVideoCopy(encoder) {
		log.Info().Msg("video is copied, not re-encoded")
		return
	}
	r := BuildResourceProfile(encoder, backend, decodeThreads, hwdecode)
	if r.DecodeHW {
		log.Info().Str("decode", r.DecodeLabel()).Str("encode", backend).Str("encoder", encoder).Msgf("full hardware pipeline: %s", backend)
		return
	}
	if !r.Warn {
		log.Info().Str("decode", r.DecodeLabel()).Str("encode", "software").Msg("resource profile")
		return
	}
	log.Warn().
		Str("decode", r.DecodeLabel()).
		Str("encode", backend).
		Str("encoder", encoder).
		Str("try", r.GovernorHint()).
		Msg("resource profile: software decode + hardware encode running concurrently; combined CPU+GPU load is not capped by smelt — see --decode-threads and --workers, or throttle at the OS level")
}

// Run transcodes all files, logging results via zerolog. Blocks until done.
// It is a thin wrapper over RunWithCallbacks so both entry points share one
// dispatch loop; the callbacks here just translate events into log lines.
func (p *Pool) Run(ctx context.Context, files []scanner.MediaFile) error {
	start := time.Now()
	enc, backend := p.Resolve(ctx)
	log.Info().
		Str("codec", p.cfg.Codec).
		Str("hwaccel", p.cfg.HWAccel).
		Str("encoder", enc).
		Str("backend", backend).
		Msg("encoder selected")
	LogResourceProfile(enc, backend, p.cfg.DecodeThreads, p.cfg.HWDecode)

	var failed, kept atomic.Int64

	p.RunWithCallbacks(ctx, files,
		func(ev ffmpeg.ProgressEvent) {
			log.Debug().
				Str("file", filepath.Base(ev.FilePath)).
				Int("pct", int(ev.Percent*100)).
				Float64("speed", ev.Speed).
				Dur("eta", ev.ETA).
				Msg("progress")
		},
		func(f scanner.MediaFile, err error) {
			LogOutcome(f, err)
			switch {
			case err == nil:
			case KeptOriginal(err):
				kept.Add(1)
			default:
				failed.Add(1)
			}
		},
	)

	errCount := int(failed.Load())
	log.Info().
		Int("ok", len(files)-errCount-int(kept.Load())).
		Int("kept_original", int(kept.Load())).
		Int("failed", errCount).
		Dur("elapsed", time.Since(start)).
		Msg("transcode complete")

	if errCount > 0 {
		return fmt.Errorf("%d file(s) failed to transcode", errCount)
	}
	return nil
}

// RunTracked is like RunWithCallbacks but also upserts per-file progress into
// the history DB. runID must match a row already inserted via db.StartRun;
// call db.FinishRun after this returns to close the run record.
// onComplete may be nil.
func (p *Pool) RunTracked(
	ctx context.Context,
	files []scanner.MediaFile,
	runID string,
	onComplete func(scanner.MediaFile, error),
) {
	wrapped := func(ev ffmpeg.ProgressEvent) {
		if p.db != nil {
			speed := ""
			if ev.Speed > 0 {
				speed = fmt.Sprintf("%.2fx", ev.Speed)
			}
			_ = p.db.UpdateJob(runID, ev.FilePath, "running", ev.Percent, speed)
		}
	}
	wrappedDone := func(f scanner.MediaFile, err error) {
		if p.db != nil {
			status, msg := "done", ""
			switch {
			case err != nil && ctx.Err() != nil:
				status, msg = "skipped", "cancelled"
			case KeptOriginal(err):
				status, msg = "skipped", err.Error()
			case err != nil:
				status, msg = "failed", err.Error()
			}
			_ = p.db.FinishJob(runID, f.Path, status, msg)
		}
		if onComplete != nil {
			onComplete(f, err)
		}
	}
	p.RunWithCallbacks(ctx, files, wrapped, wrappedDone)
}

// RunWithCallbacks is like Run but fires onProgress and onComplete for each
// file so callers (e.g. the TUI) can react to individual events.
func (p *Pool) RunWithCallbacks(
	ctx context.Context,
	files []scanner.MediaFile,
	onProgress func(ffmpeg.ProgressEvent),
	onComplete func(scanner.MediaFile, error),
) {
	p.resolveEncoder(ctx)
	var wg sync.WaitGroup
	// Sequential dispatcher: block at the pause gate, then take a worker slot,
	// then spawn. Pausing stops new dispatch here while in-flight jobs run on;
	// the semaphore still bounds concurrency.
	for _, f := range files {
		if err := p.gate.wait(ctx); err != nil {
			if onComplete != nil {
				onComplete(f, err)
			}
			continue
		}
		if err := p.sem.Acquire(ctx, 1); err != nil {
			if onComplete != nil {
				onComplete(f, err)
			}
			continue
		}
		f := f
		wg.Go(func() {
			defer p.sem.Release(1)
			err := p.transcode(ctx, f, onProgress)
			if onComplete != nil {
				onComplete(f, err)
			}
		})
	}
	wg.Wait()
}

// transientSuffix names the in-progress artifact ffmpeg writes to. It never
// survives a run: renamed to the final path on success, deleted on any failure.
const transientSuffix = ".transcoded"

func (p *Pool) transcode(ctx context.Context, f scanner.MediaFile, onProgress func(ffmpeg.ProgressEvent)) (err error) {
	dst := OutputPath(f, p.cfg)
	if err = os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", filepath.Dir(dst), err)
	}

	tmp := transientPath(dst, f.Path)
	// Delete the partial artifact on any failure, including context cancellation.
	defer func() {
		if err != nil {
			_ = os.Remove(tmp)
		}
	}()

	spec := ffmpeg.EncodeSpec{
		Codec:         p.cfg.Codec,
		CRF:           p.cfg.CRF,
		Preset:        p.cfg.Preset,
		AudioCodec:    p.cfg.AudioCodec,
		AudioBitrate:  p.cfg.AudioBitrate,
		SubtitleMode:  p.cfg.SubtitleMode,
		DecodeThreads: p.cfg.DecodeThreads,
		ChunkDuration: p.cfg.ChunkDuration,
		ChunkCooldown: p.cfg.ChunkCooldown,
		ExtraArgs:     p.cfg.ExtraArgs,
		Container:     strings.TrimPrefix(filepath.Ext(dst), "."),
		Encoder:       p.encoder,
		Backend:       p.backend,
	}
	attrs := p.decideDecode(ctx, f.Path, &spec)
	p.applyHDR(ctx, f.Path, &spec)
	if err = p.selectTracks(ctx, f.Path, &spec); err != nil {
		return err
	}
	if err = p.applyMaxHeight(ctx, f.Path, attrs, &spec); err != nil {
		return err
	}
	p.checkChunkable(&spec)

	heat, err := p.governor(ctx)
	if err != nil {
		return err
	}
	heatLost := func() error { return nil }
	if heat != nil {
		session := heat.Session()
		heatLost = session.Err
		spec.Attach = session.Attach
		defer func() {
			peak, avg, load := session.Stats()
			log.Info().Str("file", f.Path).Int("limit_c", heat.Limit()).Int("avg_c", avg).Int("peak_c", peak).
				Int("load_pct", int(load*100+0.5)).Msg("temperature")
		}()
	}

	start := time.Now()
	err = ffmpegRun(ctx, f.Path, tmp, spec, onProgress)
	if lost := heatLost(); lost != nil {
		p.record(ctx, f, dst, spec, time.Since(start), lost)
		return lost
	}
	if err != nil && spec.DecodeBackend != "" && ctx.Err() == nil {
		// Retry exactly once with software decode. No stderr classification —
		// one wasted attempt on a genuine encode failure is an acceptable cost
		// for not parsing ffmpeg output heuristically. The probe cache entry is
		// evicted so identical files re-probe instead of repeating this cycle.
		if _, isExec := err.(*ffmpeg.ExecError); isExec {
			_ = os.Remove(tmp)
			ffmpeg.EvictDecodeCache(spec.DecodeBackend, attrs)
			log.Warn().Err(err).Str("file", f.Path).Msg("hw decode failed, retrying with software decode")
			if spec.Backend == "nvenc" {
				log.Info().Msg("hint: consumer GeForce caps concurrent NVDEC/NVENC sessions; if retries recur at scale, lower --workers")
			}
			spec.DecodeBackend = ""
			if err = ffmpegRun(ctx, f.Path, tmp, spec, onProgress); err != nil && heatLost() != nil {
				err = heatLost()
			}
		}
	}
	if err == nil {
		err = p.keepDynamicHDR(ctx, f, tmp)
	}
	if err != nil {
		p.record(ctx, f, dst, spec, time.Since(start), err)
		return err
	}

	// --inplace is about to replace the original: refuse unless the new file
	// is demonstrably a sane encode of it. ffmpeg exiting 0 is not enough (a
	// truncated or empty output also exits 0 in some failure modes).
	if p.cfg.InPlace {
		if verr := verifyOutput(ctx, f.Path, tmp); verr != nil {
			err = fmt.Errorf("refusing to replace %s: %w", f.Path, verr)
			p.record(ctx, f, dst, spec, time.Since(start), err)
			return err
		}
	}

	if p.cfg.OnlyIfSmaller {
		fi, serr := os.Stat(tmp)
		if serr != nil {
			err = fmt.Errorf("output missing: %w", serr)
			return err
		}
		if src, serr := os.Stat(f.Path); serr == nil && fi.Size() >= src.Size() {
			err = &notSmallerError{newSize: fi.Size(), srcSize: src.Size()}
			p.recordKept(f, spec, time.Since(start))
			return err
		}
	}

	// Preserve the source file's permission bits on the output so that
	// restricted files (e.g. 0600) are not silently opened up after transcode.
	if f.Mode != 0 {
		if chmodErr := os.Chmod(tmp, f.Mode.Perm()); chmodErr != nil {
			log.Warn().Err(chmodErr).Str("file", f.Path).Msg("could not preserve file permissions")
		}
	}

	if err = os.Rename(tmp, dst); err != nil {
		return fmt.Errorf("rename %s -> %s: %w", tmp, dst, err)
	}
	p.record(ctx, f, dst, spec, time.Since(start), nil)
	return nil
}

// keepDynamicHDR re-inserts the source's Dolby Vision and HDR10+ metadata into
// the encode at tmp under --keep-dynamic-hdr. Plan has already blocked files
// whose metadata can't be kept, unless the user accepted losing it.
func (p *Pool) keepDynamicHDR(ctx context.Context, f scanner.MediaFile, tmp string) error {
	if !p.cfg.KeepDynamicHDR || ffmpeg.IsVideoCopy(p.cfg.Codec) {
		return nil
	}
	d, err := probeDynamicHDR(ctx, f.Path)
	if err != nil || !d.Any() {
		return nil
	}
	if problem := keepProblem(d, f, p.cfg); problem != "" {
		log.Warn().Str("file", f.Path).Msg("dropped dynamic HDR metadata: " + problem)
		return nil
	}
	log.Info().Str("file", f.Path).Str("metadata", d.Kinds()).Msg("re-inserting dynamic HDR metadata")
	if err := reinject(ctx, f.Path, tmp, d); err != nil {
		return fmt.Errorf("keep %s metadata: %w", d.Kinds(), err)
	}
	return nil
}

// notSmallerError ends a file whose encode did not shrink it under
// --only-if-smaller. The original is untouched, so it is not a failure.
type notSmallerError struct{ newSize, srcSize int64 }

func (e *notSmallerError) Error() string {
	return fmt.Sprintf("kept the original: the new file was not smaller (%.1f MB, original %.1f MB)", float64(e.newSize)/1e6, float64(e.srcSize)/1e6)
}

// KeptOriginal reports whether err means the encode was discarded for not
// being smaller, rather than having failed.
func KeptOriginal(err error) bool {
	var e *notSmallerError
	return errors.As(err, &e)
}

// LogOutcome logs how one file ended.
func LogOutcome(f scanner.MediaFile, err error) {
	switch {
	case err == nil:
		log.Info().Str("file", f.Path).Msg("done")
	case KeptOriginal(err):
		log.Info().Str("file", f.Path).Msg(err.Error())
	default:
		log.Error().Err(err).Str("file", f.Path).Msg("failed")
	}
}

// recordKept remembers a discarded encode so later runs don't repeat it: the
// record names the source as its own, same-sized output (see db.KeptOriginal).
func (p *Pool) recordKept(f scanner.MediaFile, spec ffmpeg.EncodeSpec, elapsed time.Duration) {
	if p.db == nil {
		return
	}
	if err := p.db.Insert(db.Record{
		SourcePath: f.Path, SourceMtime: f.Mtime, SourceSize: f.Size,
		OutputPath: f.Path, OutputSize: f.Size,
		TargetCodec: spec.Codec, Encoder: spec.Encoder, Backend: spec.Backend,
		CRF: spec.CRF, Preset: spec.Preset, ElapsedMs: elapsed.Milliseconds(),
		Status: "done", CompletedAt: time.Now(),
	}); err != nil {
		log.Warn().Err(err).Str("file", f.Path).Msg("db: failed to record kept original")
	}
}

// applyMaxHeight sets the downscale for a source taller than --max-height.
// attrs may be nil (software runs don't probe). A failed probe is an error:
// the caller asked for a size limit that could not be checked.
func (p *Pool) applyMaxHeight(ctx context.Context, path string, attrs *ffmpeg.FileAttrs, spec *ffmpeg.EncodeSpec) error {
	limit := int64(p.cfg.MaxHeight)
	if limit <= 0 {
		return nil
	}
	if attrs == nil {
		var err error
		if attrs, err = probeAttrs(ctx, path); err != nil {
			return fmt.Errorf("read video size for --max-height: %w", err)
		}
	}
	if attrs.Height <= limit {
		return nil
	}
	spec.ScaleHeight = int(limit)
	spec.ScaleWidth = max(2, int((attrs.Width*limit+attrs.Height)/(2*attrs.Height))*2)
	return nil
}

// verifyOutput checks that the freshly encoded out is a plausible replacement
// for src: it must be readable, contain a video stream, and have (when both
// durations are known) about the same duration. Tolerance is 2 s or 2%,
// whichever is larger, to allow for container timestamp rounding.
func verifyOutput(ctx context.Context, src, out string) error {
	fi, err := os.Stat(out)
	if err != nil {
		return fmt.Errorf("output missing: %w", err)
	}
	if fi.Size() == 0 {
		return errors.New("output is empty")
	}
	h, err := probeHealth(ctx, out)
	if err != nil {
		return fmt.Errorf("output is unreadable: %w", err)
	}
	if !h.HasVideo {
		return errors.New("output has no video stream")
	}
	in, err := probeHealth(ctx, src)
	if err != nil || in.Duration <= 0 || h.Duration <= 0 {
		return nil // can't compare durations; the structural checks passed
	}
	diff := (h.Duration - in.Duration).Abs()
	tol := max(in.Duration/50, 2*time.Second)
	if diff > tol {
		return fmt.Errorf("output duration %s differs from source %s by more than %s", h.Duration.Round(time.Second), in.Duration.Round(time.Second), tol.Round(time.Second))
	}
	return nil
}

// checkChunkable turns chunking off for a run whose extra ffmpeg args would be
// applied to every chunk independently (a trim, an fps change, a custom map):
// that cannot match a single-pass encode, so fall back to one pass instead of
// silently producing a different file.
func (p *Pool) checkChunkable(spec *ffmpeg.EncodeSpec) {
	if spec.ChunkDuration <= 0 {
		return
	}
	if bad := ffmpeg.ChunkUnsafeArgs(spec.ExtraArgs); len(bad) > 0 {
		p.chunkArgsWarn.Do(func() {
			log.Warn().Strs("args", bad).Msg("--chunk-duration ignored: these --ffmpeg-arg values change the timeline and cannot be applied per chunk; encoding in a single pass")
		})
		spec.ChunkDuration = 0
		spec.ChunkCooldown = 0
	}
}

// applyHDR carries an HDR source's colour tags and static metadata onto spec.
// A probe failure leaves spec untouched (the file is treated as SDR). H.264
// cannot carry 10-bit HDR through the common 8-bit builds, so that target is
// flagged instead of silently degrading.
func (p *Pool) applyHDR(ctx context.Context, path string, spec *ffmpeg.EncodeSpec) {
	if ffmpeg.IsVideoCopy(spec.Codec) {
		return // the stream already carries it
	}
	hdr, err := probeHDR(ctx, path)
	if err != nil {
		log.Debug().Err(err).Str("file", path).Msg("HDR probe failed; treating the source as SDR")
		return
	}
	if hdr == nil {
		return
	}
	spec.HDR = hdr
	if ffmpeg.CodecName(spec.Codec) == "h264" {
		log.Warn().Str("file", path).Msg("HDR source with an H.264 target: H.264 cannot reliably carry 10-bit HDR; use --codec h265 or av1 to keep it")
		return
	}
	log.Info().Str("file", path).Str("transfer", hdr.ColorTransfer).Bool("static_metadata", hdr.HasStaticMetadata()).Msg("HDR source: preserving colour tags and metadata")
}

// selectTracks narrows spec to the languages asked for. Audio falls back to
// every track when none matches, so a mislabelled file never comes out silent.
// A failed probe is an error: guessing could drop tracks the user wanted.
func (p *Pool) selectTracks(ctx context.Context, path string, spec *ffmpeg.EncodeSpec) error {
	if len(p.cfg.AudioLangs) == 0 && len(p.cfg.SubLangs) == 0 {
		return nil
	}
	tracks, err := ffmpeg.ProbeTracks(ctx, path)
	if err != nil {
		return fmt.Errorf("probe track languages of %s: %w", path, err)
	}
	if len(p.cfg.AudioLangs) > 0 {
		keep, matched := ffmpeg.SelectTracks(tracks.Audio, p.cfg.AudioLangs)
		if matched {
			spec.AudioTracks = keep
		} else if len(tracks.Audio) > 0 {
			log.Warn().Str("file", path).Strs("audio_lang", p.cfg.AudioLangs).Msg("no audio track in the requested language; keeping all audio")
		}
	}
	if len(p.cfg.SubLangs) > 0 {
		spec.SubTracks, _ = ffmpeg.SelectTracks(tracks.Subs, p.cfg.SubLangs)
	}
	return nil
}

// governor returns the run's temperature governor, or nil when --max-temp is
// off. A limit that cannot be enforced is an error: running at full speed
// anyway is what the user asked to prevent.
func (p *Pool) governor(ctx context.Context) (*thermal.Governor, error) {
	limit, err := thermal.ParseLimit(p.cfg.MaxTemp)
	if err != nil || limit == thermal.Off {
		return nil, err
	}
	p.heatMu.Lock()
	defer p.heatMu.Unlock()
	if p.heat == nil {
		if p.heat, err = thermal.New(ctx, limit, p.backend == "nvenc"); err != nil {
			return nil, fmt.Errorf("--max-temp: %w", err)
		}
	}
	return p.heat, nil
}

// decideDecode settles the per-file video pipeline on spec: bit-depth routing
// (shapes the device can't encode faithfully take the full software pipeline)
// and the hardware-decode decision. Runs after the plan's skip decision, so
// skipped files never pay a probe. Returns the file's attrs so a runtime
// failure can evict the decode-probe cache entry. Any probe failure leaves
// spec untouched — software decode + the resolved encoder, exactly v0.20.0
// behavior.
func (p *Pool) decideDecode(ctx context.Context, path string, spec *ffmpeg.EncodeSpec) *ffmpeg.FileAttrs {
	if p.backend == "" {
		return nil
	}
	attrs, err := probeAttrs(ctx, path)
	if err != nil || attrs.PixFmt == "" {
		return nil
	}
	depth := ffmpeg.HWPipelineBitDepth(attrs.PixFmt)
	if depth == 0 {
		// 12-bit / 4:2:2 / 4:4:4 / exotic: the hardware pipeline's nv12/p010
		// surfaces would destroy chroma or depth — full software pipeline.
		p.softwarePipeline(spec)
		log.Info().Str("file", path).Str("pix_fmt", attrs.PixFmt).Msg("source shape unsupported by the hardware pipeline; using the software pipeline")
		return attrs
	}
	if depth == 10 {
		if !probeEncoder10Bit(ctx, p.encoder, p.backend) {
			p.tenBitWarn.Do(func() {
				log.Warn().Str("encoder", p.encoder).Msg("device cannot encode 10-bit (main10): 10-bit files take the full software pipeline instead of being silently flattened to 8-bit")
			})
			log.Info().Str("file", path).Msg("10-bit source without main10 encode: software pipeline")
			p.softwarePipeline(spec)
			return attrs
		}
		spec.SourceBitDepth = 10
	} else {
		spec.SourceBitDepth = 8
	}
	if strings.EqualFold(p.cfg.HWDecode, "off") {
		return attrs
	}
	if probeDecode(ctx, p.backend, path, attrs) {
		spec.DecodeBackend = p.backend
		if p.cfg.DecodeThreads > 0 {
			log.Debug().Str("file", path).Msg("--decode-threads omitted while hardware decode is active")
		}
	} else {
		shape := attrs.VideoCodec + "/" + attrs.Profile + "/" + attrs.PixFmt
		if _, seen := p.decodeMissLogged.LoadOrStore(shape, struct{}{}); !seen {
			log.Debug().Str("shape", shape).Str("backend", p.backend).Msg("source shape not hw-decodable on this device; software decode")
		}
	}
	return attrs
}

// softwarePipeline routes one file through the full software pipeline
// (software decode + software encode) without touching the run-level
// resolution other files use.
func (p *Pool) softwarePipeline(spec *ffmpeg.EncodeSpec) {
	spec.Encoder = ffmpeg.SoftwareEncoder(spec.Codec)
	spec.Backend = ""
	spec.DecodeBackend = ""
	spec.SourceBitDepth = 0
	// A preset chosen for the hardware encoder's namespace (e.g. nvenc p5)
	// would be rejected by the software encoder; snap to its default then.
	if !slices.Contains(ffmpeg.PresetsFor("", spec.Encoder), spec.Preset) {
		spec.Preset = ffmpeg.DefaultPreset("", spec.Encoder)
	}
}

// record persists a transcode outcome to the history DB (no-op when DB is nil).
func (p *Pool) record(ctx context.Context, f scanner.MediaFile, dst string, spec ffmpeg.EncodeSpec, elapsed time.Duration, transcodeErr error) {
	if p.db == nil {
		return
	}
	var outSize int64
	if fi, err := os.Stat(dst); err == nil {
		outSize = fi.Size()
	}
	if transcodeErr != nil && ctx.Err() != nil {
		return // stopped on request, which is not a failure of the file
	}
	status, errMsg := "done", ""
	if transcodeErr != nil {
		status = "failed"
		errMsg = transcodeErr.Error()
	}
	r := db.Record{
		SourcePath:  f.Path,
		SourceMtime: f.Mtime,
		SourceSize:  f.Size,
		OutputPath:  dst,
		OutputSize:  outSize,
		TargetCodec: spec.Codec,
		Encoder:     spec.Encoder,
		Backend:     spec.Backend,
		CRF:         spec.CRF,
		Preset:      spec.Preset,
		ElapsedMs:   elapsed.Milliseconds(),
		Status:      status,
		ErrorMsg:    errMsg,
		CompletedAt: time.Now(),
	}
	if err := p.db.Insert(r); err != nil {
		log.Warn().Err(err).Str("file", f.Path).Msg("db: failed to record transcode")
	}
}

// Plan filters a scanned file list down to what actually needs transcoding.
// Non-inplace runs drop (a) our own previously generated outputs
// (`*<suffix><ext>`) and (b) sources whose output already exists. In-place runs
// probe each file's video codec and drop those already in the target codec.
// cfg.Force disables all skipping. database may be nil (disables DB-based skip).
//
// Every remaining candidate is also checked with BlockReason: a file whose
// Dolby Vision or HDR10+ metadata would be lost without the user's say-so is
// excluded and counted in blocked rather than silently degraded, and the
// reason is logged.
func Plan(ctx context.Context, files []scanner.MediaFile, cfg *config.Config, database *db.DB) (todo []scanner.MediaFile, skipped, blocked int) {
	if cfg.InPlace {
		// Never treat smelt's own transient artifacts (a partial from an
		// interrupted run, chunk files) as sources to replace in place.
		own := files[:0:0]
		for _, f := range files {
			if isOwnOutput(f.Path, "") {
				skipped++
				continue
			}
			// Replacing a symlink in place swaps the link for a regular file
			// (breaking the link) while its target is also in the list and
			// gets encoded a second time. Leave links alone.
			if fi, err := os.Lstat(f.Path); err == nil && fi.Mode()&os.ModeSymlink != 0 {
				log.Warn().Str("file", f.Path).Msg("skipped: symlink (--inplace would replace the link with a regular file); transcode the link's target instead")
				skipped++
				continue
			}
			own = append(own, f)
		}
		var inplaceSkipped int
		todo, inplaceSkipped = planInplace(own, cfg, database, func(p string) (string, error) {
			return ffmpeg.ProbeVideoCodec(ctx, p)
		}, func(p string) bool {
			attrs, err := probeAttrs(ctx, p)
			return err == nil && attrs.Height > int64(cfg.MaxHeight)
		})
		skipped += inplaceSkipped
	} else {
		claimed := map[string]string{} // final output path -> source that claimed it
		for _, f := range files {
			if isOwnOutput(f.Path, cfg.Suffix) {
				skipped++
				continue
			}
			if first, dup := claimed[OutputPath(f, cfg)]; dup {
				// Two sources would write the same file (e.g. a.mkv and a.mp4
				// with --to mkv); running both concurrently corrupts the output.
				log.Warn().Str("file", f.Path).Str("conflicts_with", first).Str("output", OutputPath(f, cfg)).Msg("skipped: same output path as another source; rename one or use --output-dir")
				skipped++
				continue
			}
			if !cfg.Force {
				if _, err := os.Stat(OutputPath(f, cfg)); err == nil {
					skipped++
					continue
				}
				if keptBefore(f, cfg, database) {
					skipped++
					continue
				}
			}
			if len(cfg.SkipSourceCodecs) > 0 {
				if cur, err := ffmpeg.ProbeVideoCodec(ctx, f.Path); err == nil && isSkippedSource(cur, cfg.SkipSourceCodecs) {
					skipped++
					continue
				}
			}
			claimed[OutputPath(f, cfg)] = f.Path
			todo = append(todo, f)
		}
	}

	if ffmpeg.IsVideoCopy(cfg.Codec) && !cfg.Force {
		changing := todo[:0]
		for _, f := range todo {
			if copyChangesNothing(ctx, f.Path, cfg) {
				skipped++
				continue
			}
			changing = append(changing, f)
		}
		todo = changing
	}

	kept := todo[:0]
	for _, f := range todo {
		if reason := BlockReason(ctx, f, cfg); reason != "" {
			blocked++
			log.Warn().Str("file", f.Path).Msg("blocked: " + reason)
			continue
		}
		kept = append(kept, f)
	}
	return kept, skipped, blocked
}

// BlockReason says why f must not be transcoded under cfg, or "" if it may.
// A file is blocked when the encode would drop its Dolby Vision layer, or its
// Dolby Vision or HDR10+ metadata under --keep-dynamic-hdr, without
// --i-know-this-drops-hdr. An unreadable file is not blocked: the encode
// reports what is wrong with it.
func BlockReason(ctx context.Context, f scanner.MediaFile, cfg *config.Config) string {
	if !cfg.KeepDynamicHDR && cfg.AllowHDRLoss {
		return ""
	}
	// Copying the video keeps the Dolby Vision layer, and mkv can describe it.
	if ffmpeg.IsVideoCopy(cfg.Codec) && strings.EqualFold(filepath.Ext(OutputPath(f, cfg)), ".mkv") {
		return ""
	}
	d, err := probeDynamicHDR(ctx, f.Path)
	if err != nil || !d.Any() {
		return ""
	}
	if cfg.KeepDynamicHDR && !ffmpeg.IsVideoCopy(cfg.Codec) {
		problem := keepProblem(d, f, cfg)
		if problem == "" || cfg.AllowHDRLoss {
			return ""
		}
		return problem + " (re-encode without it with --i-know-this-drops-hdr)"
	}
	if d.DolbyVision && !cfg.AllowHDRLoss {
		return "Dolby Vision source; re-encoding drops the Dolby Vision layer — keep it with --keep-dynamic-hdr, or pass --i-know-this-drops-hdr to proceed anyway"
	}
	return ""
}

// DynamicHDRPlan says which dynamic HDR metadata f carries that the encode
// will keep, and which it will drop, for a dry run to report.
func DynamicHDRPlan(ctx context.Context, f scanner.MediaFile, cfg *config.Config) (keep, drop string) {
	if ffmpeg.IsVideoCopy(cfg.Codec) {
		return "", ""
	}
	d, err := probeDynamicHDR(ctx, f.Path)
	if err != nil || !d.Any() {
		return "", ""
	}
	if cfg.KeepDynamicHDR && keepProblem(d, f, cfg) == "" {
		return d.Kinds(), ""
	}
	return "", d.Kinds()
}

// keepProblem says why --keep-dynamic-hdr can't keep d's metadata for f, or ""
// if it can.
func keepProblem(d ffmpeg.DynamicHDR, f scanner.MediaFile, cfg *config.Config) string {
	kinds := d.Kinds()
	if d.Codec != "hevc" {
		return fmt.Sprintf("%s metadata in a %s source can't be kept, only in h265 sources", kinds, d.Codec)
	}
	if d.DolbyVision && d.DVProfile == 5 {
		return "Dolby Vision profile 5 can't be kept: its picture is not HDR10 or SDR underneath"
	}
	if ext := filepath.Ext(OutputPath(f, cfg)); !ffmpeg.CanKeepDynamicHDR(ext) {
		return fmt.Sprintf("%s metadata can't be kept in a %s file, only in mkv or mp4", kinds, strings.TrimPrefix(ext, "."))
	}
	if d.DolbyVision && cfg.MaxHeight > 0 && d.Height > cfg.MaxHeight {
		return "Dolby Vision can't be kept when --max-height downscales the video"
	}
	if missing := ffmpeg.MissingTools(d.Tools()); len(missing) > 0 {
		return fmt.Sprintf("keeping %s metadata needs %s on $PATH", kinds, strings.Join(missing, ", "))
	}
	return ""
}

// planInplace keeps only files that aren't already in the target codec. The
// probe is injected for testability. On probe failure (or an unknown target)
// the file is kept — better to attempt a transcode than to wrongly skip.
// tooTall is only asked under --max-height, about files already in the codec.
func planInplace(files []scanner.MediaFile, cfg *config.Config, database *db.DB, probe func(string) (string, error), tooTall func(string) bool) (todo []scanner.MediaFile, skipped int) {
	if cfg.Force {
		return files, 0
	}
	target := ffmpeg.CodecName(cfg.Codec)
	needProbe := target != "" || len(cfg.SkipSourceCodecs) > 0
	for _, f := range files {
		// Transcoding a hardlinked file breaks the link (new inode) and doubles
		// disk usage; skip it when asked so seeded/deduped libraries stay intact.
		if cfg.SkipHardlinked && f.Links > 1 {
			skipped++
			continue
		}
		if keptBefore(f, cfg, database) {
			skipped++
			continue
		}
		if needProbe {
			if cur, err := probe(f.Path); err == nil {
				if target != "" && cur == target && (cfg.MaxHeight <= 0 || !tooTall(f.Path)) {
					skipped++
					continue
				}
				if isSkippedSource(cur, cfg.SkipSourceCodecs) {
					skipped++
					continue
				}
			}
		}
		todo = append(todo, f)
	}
	return todo, skipped
}

// copyChangesNothing reports whether --codec copy would only rewrite the same
// tracks into the same container. When in doubt it says no, so that the run
// tries the file and reports what is wrong with it.
func copyChangesNothing(ctx context.Context, path string, cfg *config.Config) bool {
	if !strings.EqualFold(outExt(path, cfg.Container), filepath.Ext(path)) {
		return false
	}
	tracks, err := ffmpeg.ProbeTracks(ctx, path)
	if err != nil {
		return false
	}
	if strings.EqualFold(cfg.SubtitleMode, "drop") {
		if len(tracks.Subs) > 0 {
			return false
		}
	} else if len(cfg.SubLangs) > 0 {
		if keep, _ := ffmpeg.SelectTracks(tracks.Subs, cfg.SubLangs); len(keep) < len(tracks.Subs) {
			return false
		}
	}
	if len(cfg.AudioLangs) > 0 {
		if keep, matched := ffmpeg.SelectTracks(tracks.Audio, cfg.AudioLangs); matched && len(keep) < len(tracks.Audio) {
			return false
		}
	}
	if cfg.AudioCodec != "" && !strings.EqualFold(cfg.AudioCodec, "copy") && len(tracks.Audio) > 0 {
		attrs, err := probeAttrs(ctx, path)
		return err == nil && strings.EqualFold(attrs.AudioCodec, cfg.AudioCodec)
	}
	return true
}

// keptBefore reports whether --only-if-smaller already discarded an encode of
// this exact file version, so trying again would waste the same work.
func keptBefore(f scanner.MediaFile, cfg *config.Config, database *db.DB) bool {
	return cfg.OnlyIfSmaller && database != nil && database.KeptOriginal(f.Path, f.Mtime, cfg.Codec)
}

// isSkippedSource reports whether cur matches any codec name in the skip list.
func isSkippedSource(cur string, skipCodecs []string) bool {
	return slices.ContainsFunc(skipCodecs, func(s string) bool {
		return strings.ToLower(s) == cur || ffmpeg.CodecName(s) == cur
	})
}

// isOwnOutput reports whether path looks like a file smelt itself produced:
// either a finished output ("movie.smelt.mkv") or a leftover transient artifact
// from an interrupted run ("movie.transcoded.mkv").
func isOwnOutput(path, suffix string) bool {
	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if strings.HasSuffix(stem, transientSuffix) {
		return true
	}
	return suffix != "" && strings.HasSuffix(stem, suffix)
}

// transientPath is where ffmpeg writes while encoding. It sits in the final
// destination's directory (named after the source) so the success rename stays
// on one filesystem and never collides with the source or final files. Its
// extension matches the destination so ffmpeg selects the right muxer.
func transientPath(dst, src string) string {
	base := strings.TrimSuffix(filepath.Base(src), filepath.Ext(src))
	return filepath.Join(filepath.Dir(dst), base+transientSuffix+filepath.Ext(dst))
}

// OutputPath returns the final destination for a finished transcode:
//   - --inplace:     the original path (replaced)
//   - --output-dir:  the source's relative path mirrored under that dir (original name)
//   - otherwise:     <name><Suffix><ext> alongside the source (default .smelt)
//
// The extension is the --to container when set, else the source's.
func OutputPath(f scanner.MediaFile, cfg *config.Config) string {
	if cfg.InPlace {
		return f.Path
	}
	ext := outExt(f.Path, cfg.Container)
	if cfg.OutputDir != "" {
		rel := strings.TrimSuffix(f.RelPath, filepath.Ext(f.RelPath)) + ext
		return filepath.Join(cfg.OutputDir, rel)
	}
	return strings.TrimSuffix(f.Path, filepath.Ext(f.Path)) + cfg.Suffix + ext
}

// outExt returns the output extension: the target container (with a leading
// dot) when set, otherwise the source file's extension.
func outExt(src, container string) string {
	if container != "" {
		return "." + container
	}
	return filepath.Ext(src)
}
