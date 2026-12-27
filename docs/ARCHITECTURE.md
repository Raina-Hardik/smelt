# smelt Architecture

End-to-end design of smelt: package ownership, data flow, cancellation, and
progress propagation.

---

## Package Map

```
smelt/
├── main.go                  Entry point — calls cmd.Execute()
├── cmd/                     Cobra command tree; no business logic
│   ├── root.go              Root command, persistent flags (incl. --db), SMELT_* env bindings, openDB helper
│   ├── bind.go              flag → viper key table; binds the running command's flags before it runs
│   ├── transcode.go         `smelt transcode` — delegates to scanner + worker
│   ├── tui.go               `smelt tui` — delegates to scanner + tui.Model
│   ├── check.go             `smelt check` — parallel ffprobe health check
│   ├── clean.go             `smelt clean` — remove orphaned .transcoded partial artifacts
│   ├── history.go           `smelt history` — query the SQLite history DB
│   ├── workflow.go          `smelt workflow` — emits a schedulable shell script
│   ├── watch.go             `smelt watch` — polls --src on a timer, reusing scanner+worker.Plan each pass
│   ├── each.go              `smelt each` — scans + emits one job row + one path per line (script primitive)
│   ├── match.go             `smelt match` — evaluates one Cond against a file, exit 0/1 (script primitive)
│   ├── do.go                `smelt do` — applies transcode/check to a single file, DB-tracked (script primitive)
│   ├── next.go              `smelt next` — claims the next queued file (script primitive)
│   ├── finishrun.go         `smelt finish-run` — reconciles + closes a tracked run (script primitive)
│   ├── serve.go             `smelt serve` — starts the HTTP API server (internal/server)
│   ├── config.go            `smelt config init` — writes starter config.yaml
│   └── version.go           `smelt version` — prints build metadata
└── internal/                All business logic; not importable outside the module
    ├── config/
    │   └── config.go        Config struct + Load() — reads viper state
    ├── scanner/
    │   ├── scanner.go       Scan() — filepath.WalkDir → []MediaFile (path/size/mtime/mode/links)
    │   └── links_{unix,other}.go  hardlink-count helper (build-tagged)
    ├── db/
    │   └── db.go            Open(WAL) — full state plane: transcodes, runs, jobs, programs tables + query API
    ├── ffmpeg/
    │   ├── runner.go        Run(EncodeSpec) — exec wrapper, progress parsing, typed errors
    │   ├── hdr.go           ProbeHDR + hdrArgs — HDR10/HLG colour tags and static metadata carried through re-encodes
    │   ├── accel.go         ResolveEncoder() — functional HW-encoder probe + fallback
    │   └── accel_{linux,darwin,windows,other}.go  per-GOOS hwPriority + vaapiDevice
    ├── worker/
    │   ├── pool.go          Pool — sequential dispatch, Run() + RunWithCallbacks() + RunTracked(); DB recording
    │   └── gate.go          pausable dispatch gate (TogglePause/Paused)
    ├── workflow/
    │   ├── workflow.go      Script() — render a single `smelt transcode` invocation as a shell script
    │   └── program.go       Program/Rule/Cond/Action IR + Render()/Parse()/ParseRule() — per-file decision pipelines
    ├── server/
    │   ├── server.go        Server — http.ServeMux wiring, Start(addr)
    │   ├── handlers.go      Program/run CRUD + trigger/cancel HTTP handlers, JSON (de)serialization
    │   ├── exec.go          triggerRun() — renders a Program to a script, execs it as a tracked subprocess
    │   └── exec_{unix,windows}.go  per-GOOS process-group setup for clean cancellation (SIGTERM the group on unix)
    └── tui/
        ├── model.go         bubbletea Model — editable pre-flight, Init/Update/View
        ├── progress.go      Per-file progress bar helpers
        └── styles.go        Lipgloss theme constants
```

### Ownership rules

| Package | Owns | Does NOT own |
|---|---|---|
| `cmd` | CLI surface, flag/viper binding, reading settings via viper, DB open/close | Any transcoding or scanning logic |
| `internal/config` | `Config` struct, viper deserialization | Flag definition, file I/O |
| `internal/scanner` | Directory walk, extension/permission/mtime collection | ffmpeg, workers, config |
| `internal/db` | SQLite WAL database, Record insert/query, DefaultPath, runs/jobs/programs tables | Business logic, config |
| `internal/ffmpeg` | ffmpeg/ffprobe process lifecycle, HW probe, progress parsing | Concurrency, file routing |
| `internal/worker` | Semaphore pool, job dispatch, DB recording, result aggregation | ffmpeg args, TUI state |
| `internal/workflow` | Program IR, shell-script rendering/parsing | HTTP, process execution |
| `internal/server` | HTTP routing, program storage via `internal/db`, subprocess lifecycle | Transcoding logic, script IR |
| `internal/tui` | bubbletea model, render, keybindings | Transcoding logic, scanner |

---

## Data Flow

```
CLI flags / config.yaml / env vars
          │
          ▼
    config.Load()            internal/config
          │
          │ *Config
          ▼
    scanner.Scan()           internal/scanner
          │
          │ []MediaFile
          ▼
    worker.Pool.Run()        internal/worker
    ┌─────────────────────────────────────┐
    │  goroutine per file                 │
    │    semaphore.Acquire(1)             │
    │        │                           │
    │        ▼                           │
    │    ffmpeg.Run()        internal/ffmpeg
    │    ┌─────────────────────────────┐  │
    │    │ exec.Cmd (ffmpeg process)   │  │
    │    │ stdout: -progress reports   │  │
    │    │ report → ProgressEvent      │  │
    │    │ onProgress(ev) callback     │  │
    │    └─────────────────────────────┘  │
    │    semaphore.Release(1)             │
    │    results ← Result{File, Err}      │
    └─────────────────────────────────────┘
          │
          │ chan Result
          ▼
    reporter (zerolog or TUI events)
```

### Step-by-step

1. **Config** — `config.Load()` reads viper's merged view of flags, env vars,
   and config.yaml into a `*Config` struct. All subsequent stages receive this
   struct; nothing under `internal/` except `internal/config` reads viper.
   Commands in `cmd/` read their own settings through viper too, so flags,
   env vars and config.yaml always agree.

2. **Scan** — `scanner.Scan(root, exts)` uses `filepath.WalkDir` to walk the
   source tree. It returns a `[]scanner.MediaFile` slice containing the
   absolute path, relative path, extension, size, mtime, mode, and hardlink
   count of every match. Symlinked directories are never followed (prevents
   circular-symlink infinite walks, e.g. mise `trusted-configs`); symlinked
   files are resolved via `os.Stat` so ARR/seedbox setups work correctly.
   Per-entry errors (permissions, broken symlinks) are skipped silently; only
   a failure to access root itself is returned. Scan is single-threaded and
   fast; it is not the bottleneck.

3. **Worker pool** — `worker.New(cfg, db)` constructs a `Pool` with a
   `semaphore.Weighted` of size `cfg.Workers` and a pausable dispatch gate. The
   dispatch loop is **sequential**: for each file it waits at the gate (a no-op
   unless paused via the TUI's `p`), acquires one semaphore slot, then spawns a
   goroutine that runs `ffmpeg.Run()` and releases the slot. The semaphore caps
   parallelism at exactly `cfg.Workers`; pausing withholds *new* dispatch while
   in-flight jobs run on. The encoder is resolved once per run (`ResolveEncoder`,
   a functional GPU probe) and reused for every file; the decode side is decided
   *per file* at dispatch time (see "Hardware pipeline" below). After each encode
   the result (success or failure) is written to the history DB via `pool.record()`.

4. **ffmpeg runner** — `ffmpeg.Run(ctx, src, dst, spec, onProgress)` takes a
   resolved `EncodeSpec` (codec, crf, preset, audio, container, resolved
   encoder/backend, passthrough args), builds the argument list, starts the
   process with `-progress pipe:1`, and reads its key=value reports from
   stdout. Each report emits a `ProgressEvent` via the `onProgress` callback;
   stderr is kept for error messages. On process exit, `cmd.Wait()` returns; a non-zero
   exit produces an `*ExecError`; an OS-level failure (fork, pipe) produces an
   `*OSError`. The caller can distinguish these with a type switch.

5. **Result aggregation** — `Pool.Run()` (the CLI path) is a thin wrapper over
   `Pool.RunWithCallbacks()`: it passes zerolog callbacks, tallies failures with
   an atomic counter, and returns a summary error if any files failed. The TUI
   passes callbacks that forward typed `tea.Msg` values to its event channel.
   Both share the one dispatch loop.

6. **Reporter** — In CLI mode the pool logs each event via `zerolog`. In TUI
   mode the callbacks send typed `tea.Msg` values to a buffered channel that
   the bubbletea event loop drains.

---

## Hardware pipeline

The **same-device invariant**: when hardware decode is active, decode happens
on the *same* device the resolved encoder uses — the VAAPI render node, the
QSV device, the CUDA GPU. There is no cross-device mode (decode on iGPU,
encode on dGPU); frames never cross a device boundary. Either the whole video
pipeline lives on one device, or decode is software. In `EncodeSpec` terms:
`DecodeBackend` is either `""` (software decode) or equal to `Backend`.

Two functional probe layers, both cached, neither trusting `ffmpeg -encoders`
/ `-decoders` listings (compiled-in ≠ usable):

1. **Encoder probe** (`probeEncoder`) — once per run, a tiny lavfi test encode
   per candidate backend. Cached per encoder name; only positive results are
   cached (a timeout under load is not evidence of absence). When a run
   contains ≥1 ten-bit source, the encoder is additionally probed for `main10`
   with a p010 lavfi source (cache key `<enc>:main10`).
2. **Decode probe** (`ProbeDecode`) — lazy, per file *shape*, at dispatch time
   inside the worker: decodes 3 frames of the actual file with the backend's
   hwaccel args. Cache key is `(backend, codec, profile, pix_fmt)` — not the
   file path — so a library of identically-shaped files pays one ~1 s probe.
   Negative results mean software decode for that shape (silently; this is
   normal). A hardware-decode *runtime* failure evicts the positive cache
   entry for that shape so identical files don't all pay a fail-then-retry
   cycle. Probes never run for files the plan already skipped.

**Per-file fallback**: if ffmpeg exits non-zero while hardware decode was
active, the worker deletes the transient, logs a warning, and retries that
file exactly once with software decode (same encoder, `-threads` cap
restored). No stderr classification — one wasted attempt on a genuine encode
failure is an acceptable cost for not parsing ffmpeg stderr heuristically. A
second failure is a normal file failure, counted once.

**Bit depth**: `ProbeAttrs` derives the source bit depth from `pix_fmt`.
10-bit sources ride the hardware pipeline only when the device's encoder
passed the `main10` probe (`-profile:v main10` on `hevc_*`; AV1 encoders take
10-bit input without a profile flag). If it didn't, the whole file takes the
software pipeline — smelt never silently flattens 10-bit content to 8-bit.
Sources that are neither 8-bit nor supported 10-bit (12-bit, 4:2:2, 4:4:4)
always take the software pipeline. On the software-decode VAAPI path, the
upload filter is bit-depth aware: `format=nv12,hwupload` (8-bit) /
`format=p010,hwupload` (10-bit).

Command shapes (validated on real hardware; `[10bit]` = only for 10-bit
sources on a main10-capable device):

```
vaapi:  -vaapi_device <node> -hwaccel vaapi -hwaccel_output_format vaapi \
          -i src … -c:v hevc_vaapi -rc_mode CQP -qp <crf> [10bit: -profile:v main10]
qsv:    -init_hw_device qsv=qsv:hw_any -hwaccel qsv -hwaccel_output_format qsv \
          -i src … -c:v hevc_qsv -q:v <crf> [10bit: -profile:v main10]
nvenc:  -hwaccel cuda -hwaccel_output_format cuda \
          -i src … -c:v hevc_nvenc -rc vbr -cq <crf> [10bit: -profile:v main10]
```

No upload filter on any hardware-decode shape — frames are already device
surfaces. `amf` and `videotoolbox` are encode-only backends this release:
`ProbeDecode` returns false for them without probing, so decode is always
software there.

---

## Cancellation

Context cancellation propagates as follows:

```
cobra cmd.Context()       ← cancelled on OS signal (SIGINT/SIGTERM)
      │
      ▼
pool.Run(ctx, ...)
      │
      ▼
semaphore.Acquire(ctx, 1) ← returns ctx.Err() if cancelled while waiting
      │
      ▼
ffmpeg.Run(ctx, ...)
      │
      ▼
exec.CommandContext(ctx, "ffmpeg", ...)
      │                   ← ctx cancellation sends SIGKILL to ffmpeg child
      ▼
cmd.Wait()                ← returns *exec.ExitError with exit -1
      │
      ▼
*OSError{Err: ctx.Err()}  ← propagated back up the call stack
```

Key invariants:
- No goroutine blocks indefinitely after context cancellation.
- The transient working file (`<name>.transcoded<ext>`) is deleted by the worker
  on any non-zero ffmpeg exit, including cancellation; it never survives a run.
  The final `.smelt` output only exists after a successful rename.
- The TUI derives a cancellable child of `cmd.Context()` and calls its cancel
  func on `q`/`Q`, so an in-app quit kills in-flight ffmpeg even without an OS
  signal; on `q` it then waits for the pool to drain before exiting.

---

## Progress Event Flow

```
ffmpeg stdout (-progress pipe:1)
      │
      │  "out_time_us=83450000", "speed=1.02x", "progress=continue"
      ▼
readProgress(stdout, ...)
      │
      ▼
ProgressEvent{FilePath, Current, Total, Percent, Speed, ETA}
      │
      ▼
onProgress(ev) callback
      │
      ├─── CLI mode: zerolog.Debug().Float64("pct", ...).Msg("progress")
      │
      └─── TUI mode: events chan <- progressMsg{ev}
                           │
                           ▼
                    listenForEvent(events) → tea.Cmd
                           │
                           ▼
                    model.Update(progressMsg)
                           │
                           ▼
                    fileItems[i].prog.SetPercent(ev.Percent)
                           │
                           ▼
                    progress.Model.View() → rendered bar
```

`ffprobe` is run once per file at the start of transcoding to obtain the total
duration, which is used to compute `Percent`. If `ffprobe` fails (e.g., the
file has no duration metadata), `Percent` is `0` and the progress bar is
indeterminate.

---

## Error Types

`internal/ffmpeg` exposes two typed errors:

```go
// ExecError: ffmpeg ran but exited non-zero.
type ExecError struct {
    FilePath string
    ExitCode int
    Stderr   string  // last 200 bytes of stderr
}

// OSError: failure before or after ffmpeg runs (fork, pipe, context cancel).
type OSError struct {
    FilePath string
    Err      error   // wraps the original error; unwrappable
}
```

Callers distinguish them with a type switch:

```go
switch err := err.(type) {
case *ffmpeg.ExecError:
    log.Error().Int("exit_code", err.ExitCode).Msg("ffmpeg error")
case *ffmpeg.OSError:
    if errors.Is(err, context.Canceled) {
        // user cancelled
    }
}
```

---

## TUI Event Loop

```
tui.Model.Init()
    │
    └── return tea.Batch(resolveCmd(), scanCmd())
            resolveCmd  ← probes the encoder off-thread; sends resolvedMsg
            scanCmd     ← scanner.Scan + worker.Plan off-thread; sends scanDoneMsg

  ── scanning state (TUI is open, scan running in background) ──
    scanDoneMsg arrives → file list built; pre-flight screen shown
    (or scanDoneMsg.err → error screen shown, only q works)

  ── editable pre-flight screen ──
    user edits codec/crf/preset/hwaccel/workers, then presses enter/s
    │
    └── pool = worker.New(cfg);  go pool.RunWithCallbacks(...)
            sends progressMsg / completeMsg / allDoneMsg → events chan
        return listenForEvent(events)  ← begin draining the channel

tui.Model.Update(msg)
    │
    ├── resolvedMsg  → record the concrete encoder for the hwaccel row
    │
    ├── progressMsg  → update fileItems[i].percent, SetPercent → animation Cmd
    │                  return listenForEvent(events)  ← re-subscribe
    │
    ├── completeMsg  → mark done/error/cancelled, append log, update list item
    │                  return listenForEvent(events)
    │
    ├── allDoneMsg   → mark finished (or quit, if cancelling)
    │
    ├── progress.FrameMsg → tick all active progress.Model.Update()
    │
    └── tea.KeyMsg   → pre-flight: edit/start;  running: q/Q/p/j/k/?
```

The `listenForEvent` pattern is safe because the events channel is buffered
(capacity = `len(files)*4 + 4`), so worker goroutines never block on sends
even if the TUI event loop is momentarily busy.

---

## HTTP API (`smelt serve`)

`smelt serve` (`internal/server`) exposes the SQLite history DB and the
per-file decision engine (`internal/workflow`'s `Program` IR) over HTTP for
the dashboard WebUI. There is no separate execution engine behind the API —
every run is the same "render a script, exec it as a subprocess" model
`smelt workflow` uses for cron, just triggered over HTTP instead of a
crontab line:

```
POST /api/programs/{id}/run
      │
      ▼
handlers.go: handleRunProgram
      │  load Program{} from DB (db.GetProgram)
      │  generate run_id (uuid)
      ▼
exec.go: startProgram → triggerRun(runID, program)
      │  409 if the program is already running; the runs row is created first
      │
      │  workflow.Render(program, Options{Binary: <this executable>,
      │                             DBSet: true, DBPath: <server's --db>})
      │      ── every each/do/finish-run invocation in the rendered
      │         script gets an explicit --db flag equal to the path the
      │         server itself opened; without this the subprocess falls
      │         back to db.DefaultPath() and the server would trigger
      │         runs it can never see through its own /api/runs.
      ▼
  write script to <scripts-dir>/smelt-<run_id>.sh
  exec.Command("sh", scriptPath), SMELT_RUN_ID=<run_id>, stdout/stderr → <script>.log
      │  s.procs.Store(runID, runProc)   ← tracked for cancellation; settled when it exits
      ▼
  script runs: smelt each; N workers: while smelt next … smelt match … smelt do … done; smelt finish-run
      │  each spawned smelt subcommand uses the inherited --db to write
      │  runs/jobs rows the server's own DB handle can read back
      ▼
  scheduler.go fires the same path once a minute for programs whose cron matches
  recoverRuns() on startup re-attaches live scripts and fails dead ones

  GET /api/runs/{id}  (polled by the dashboard every ~2s while running)
      reads the same runs/jobs rows via internal/db, independent of whether
      the subprocess is still alive

  DELETE /api/runs/{id}
      looks up s.procs[runID] and sends SIGTERM to the process group
      (setSysProcAttr / exec_unix.go), so cancelling the parent `sh` also
      kills any in-flight ffmpeg child; 409 if no live process is tracked
      (already finished, or the server restarted and lost the in-memory map)
```

Programs themselves (`POST/GET/PUT/DELETE /api/programs`) are plain CRUD
against `internal/db`'s `programs` table — `workflow.Rule`/`Cond`/`Action`
carry `json` tags matching the wire format documented in `docs/CLI.md`'s API
reference (`when`/`do`/`field`/`op`/`value`/`cmd`/`args`), so a program
fetched from the API round-trips through the same JSON shape it was created
with. `POST`/`PUT` run each rule's conditions through `workflow.ValidateRule`
and reject any field/operator combination `smelt match` has no flag for with
`400` — the same check `smelt workflow --rule` applies at render time (see
`docs/WORKFLOW.md`'s operator compatibility table), so an invalid rule can't
reach the database via either path.
