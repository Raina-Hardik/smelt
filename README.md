# smelt

[![CI](https://img.shields.io/github/actions/workflow/status/Raina-Hardik/smelt/ci.yml?branch=master&label=CI)](https://github.com/Raina-Hardik/smelt/actions)
[![Go Version](https://img.shields.io/github/go-mod/go-version/Raina-Hardik/smelt)](go.mod)
[![License: ISC](https://img.shields.io/badge/License-ISC-blue.svg)](LICENSE)
[![Release](https://img.shields.io/github/v/release/Raina-Hardik/smelt)](https://github.com/Raina-Hardik/smelt/releases/latest)

Highly parallel, ffmpeg-powered media transcoding CLI and TUI. Point it at a
media library, configure codec targets and concurrency, and smelt transcodes
everything — fast, observable, and cancellable.

---

## Features

- **Parallel transcoding** — semaphore-gated worker pool, configurable to any concurrency level
- **Hardware acceleration** — `--hwaccel auto` functionally probes for a usable GPU encoder (NVENC / QSV / VAAPI / AMF / VideoToolbox) and falls back to software; on NVENC/QSV/VAAPI, decode runs on the same device too when a per-file probe confirms the source is decodable there (`--hwdecode auto`, opt out with `off`)
- **Interactive TUI** — editable pre-flight screen, live per-file progress bars, file queue, pause/resume, clean cancellation
- **HDR10 preservation** — HDR10/HLG sources keep their colour tags (primaries, transfer, matrix, range) and HDR10 static metadata (mastering display, MaxCLL/MaxFALL) through re-encodes; always on, no flag. Use h265 or av1 targets — H.264 can't reliably carry 10-bit HDR and logs a warning
- **Chunked transcode** — `--chunk-duration 10m [--chunk-cooldown 30s]` splits long files into time ranges and encodes each piece in its own ffmpeg process with a cool-down gap, bounding how long any one process runs on thermally limited hardware
- **Audio control** — stream-copy by default, or re-encode with `--audio-codec` / `--audio-bitrate`
- **Container conversion** — retarget the container with `--to mp4|mkv|webm` (mp4 gets faststart + hvc1)
- **Idempotent re-runs** — skips files already produced, or (with `--inplace`) files already in the target codec
- **Hardlink-aware** — `--skip-hardlinked` spares files hardlinked elsewhere (e.g. a seedbox/ARR setup)
- **Never makes files bigger** — `--only-if-smaller` discards an encode that did not shrink the file and remembers not to retry it; `--max-height 1080` downscales only what is taller
- **Profiles** — ready-made flag sets (`web`, `web-hevc`, `archive`, `av1`, `mobile`) built into the binary; `smelt profiles` lists them, `smelt profiles show <name>` prints the exact flags each expands to, and `config.yaml` can override a built-in or add your own
- **Workflows** — `smelt workflow` emits a schedulable, flock-guarded shell script (cron-friendly)
- **Continuous watch** — `smelt watch` polls a directory on a timer and transcodes only new or changed files, using the same skip logic as a plain `transcode` run
- **Dashboard and HTTP API** — `smelt serve` has a web dashboard built in: live per-file progress, a rule builder with script preview, schedules, run history and logs. Everything it does goes through a REST API whose contract is `api/openapi.yaml`, served at `GET /openapi.yaml` with a reference at `GET /docs`
- **Dry-run mode** — inspect the full transcode plan without touching any file
- **In-place replacement** — atomically replaces originals after a confirmed successful transcode
- **Context-aware cancellation** — Ctrl+C / `q` cleanly kills all in-flight ffmpeg processes and removes partial output

---

## Requirements

| Dependency | Minimum |
|---|---|
| Go | 1.27 |
| ffmpeg | 4.4 |
| ffprobe | 4.4 (bundled with ffmpeg) |

Both `ffmpeg` and `ffprobe` must be on `$PATH`.

---

## Install

```bash
# From source
git clone https://github.com/Raina-Hardik/smelt
cd smelt
go build -o smelt .
sudo mv smelt /usr/local/bin/

# With go install
go install github.com/Raina-Hardik/smelt@latest
```

`Raina-Hardik` is case-sensitive — the module path is declared with that exact
casing, and `raina-hardik` fails to resolve.

Right after a new tag is pushed, `@latest` can resolve to a stale prior version
for a while: the public Go module proxy caches `go list -m -versions` and can
lag behind GitHub's tags. If `go install ...@latest` doesn't pick up a release
you know exists, pin the version explicitly instead of waiting on the proxy:

```bash
GOPROXY=https://proxy.golang.org,direct go install github.com/Raina-Hardik/smelt@latest
```

---

## Quick Start

```bash
# See what would be transcoded — touches nothing
smelt transcode --src /mnt/media --ext mkv,mp4 --dry-run

# Transcode to H.265 on the GPU if available, 8 workers
smelt transcode --src /mnt/media --ext mkv,mp4 --codec h265 --hwaccel auto --workers 8

# Re-encode audio to AAC alongside the video
smelt transcode --src /mnt/media --codec h265 --audio-codec aac --audio-bitrate 192k

# Convert the container to mp4 (faststart + hvc1 for HEVC)
smelt transcode --src /mnt/media --codec h265 --to mp4

# Replace originals in-place; already-h265 files are skipped automatically
smelt transcode --src /mnt/media --inplace --codec h265 --skip-hardlinked

# Use a built-in profile (no config needed); `smelt profiles` lists them all
smelt transcode --src /mnt/media --profile archive

# Launch the interactive TUI (editable pre-flight, live progress, p to pause)
smelt tui --src /mnt/media

# Generate a schedulable nightly workflow script
smelt workflow --src /mnt/media --inplace -o nightly.sh --schedule "0 3 * * *"

# Watch a directory continuously, transcoding new files every 5 minutes
smelt watch --src /mnt/media --codec h265 --interval 5m

# Start the dashboard at http://127.0.0.1:7700 (localhost only by default)
smelt serve --addr 127.0.0.1:7700

# Generate a starter config.yaml
smelt config init
```

---

## Docker

Every tagged release publishes a multi-arch (`linux/amd64`, `linux/arm64`)
image to GHCR, built on Alpine with `ffmpeg` preinstalled:

```bash
docker pull ghcr.io/raina-hardik/smelt:latest

# One-shot transcode: mount the media directory, override the entrypoint's
# implicit subcommand with your own
docker run --rm -v /mnt/media:/media ghcr.io/raina-hardik/smelt:latest \
    transcode --src /media --codec h265 --inplace -y

# Run the dashboard: publish the port, and persist the
# history DB and rendered program scripts outside the container
docker run -d --name smelt-serve -p 127.0.0.1:7700:7700 \
    -e SMELT_API_TOKEN="$(openssl rand -hex 32 | tee smelt-token)" \
    -v smelt-data:/data \
    ghcr.io/raina-hardik/smelt:latest \
    serve --addr 0.0.0.0:7700 --db /data/history.db --scripts-dir /data/scripts
```

**Protect `smelt serve` with a token.** Anyone who can use the API can create
and run programs, which execute as the user running the server. Set
`SMELT_API_TOKEN` (or `--token-file`) and clients must send
`Authorization: Bearer <token>`; without one, the server only listens on
loopback. Traffic is plain HTTP, so use a TLS proxy or a VPN on networks you
don't trust. Requests that carry a cross-site `Origin`, or a non-loopback `Host`
while bound to loopback, are refused, and request bodies must be
`application/json`.

**Intel GPUs** work in the `linux/amd64` image: add `--device /dev/dri` and
smelt encodes, decodes and scales with Quick Sync or VAAPI. When running as a
non-root user, also add the device's group if it isn't world-readable:
`--group-add "$(stat -c %g /dev/dri/renderD128)"`. AMD and NVIDIA drivers are
not included. Without a usable GPU, smelt falls back to software.

For a self-hosted `smelt serve`, `docker-compose.yml` at the repo root wraps
the equivalent `docker run` with a healthcheck against `/api/health` and runs
as your host UID/GID (via `SMELT_UID`/`SMELT_GID`, default `1000:1000`) so
files written into the bind-mounted `./data` aren't owned by root:

```bash
SMELT_UID=$(id -u) SMELT_GID=$(id -g) docker compose up -d
```

---

## Configuration

smelt reads `./config.yaml` by default (override with `--config`). Generate a
fully annotated starter with `smelt config init`.

```yaml
smelt:
  workers: 4

transcode:
  src: /mnt/media
  codec: h265
  crf: 23
  preset: medium
  hwaccel: auto
  audio_codec: copy
  inplace: false

# web, web-hevc, archive, av1, mobile are built in — no config needed.
# Define a profile here to override a built-in field-by-field, or add your own:
profiles:
  web:
    crf: 20            # keep the built-in web profile, just raise quality
  hevc-1080p:          # a profile of your own; keys mirror transcode.* flags
    codec: h265
    crf: 22
    preset: slow
    to: mkv
    max_height: 1080
```

Most config keys can also be set via a `SMELT_`-prefixed environment variable
or the equivalent CLI flag. Precedence: `CLI flag > env var > config.yaml >
built-in default` — see [docs/CLI.md](docs/CLI.md#environment-variables) for
the full flag/env var table.

See [docs/CONFIG.md](docs/CONFIG.md) for the full schema and key reference.

---

## Running politely on constrained hardware

`--workers` bounds how many *files* run concurrently — it does nothing for a
single large file, where one ffmpeg process is free to use every core and
thread it can get. That matters most for a big software-decoded source (e.g.
10-bit 4K HEVC) on thin-and-light or otherwise thermally limited hardware.

The first remedy is hardware decode. When a hardware encoder resolves on
`nvenc`, `qsv`, or `vaapi`, smelt also decodes on that *same device* for
every file a per-file probe confirms is decodable there (`--hwdecode auto`,
the default): the whole video pipeline stays in device memory and the
CPU-heavy decode disappears entirely. Files the device can't decode — and
everything with `--hwdecode off`, or on the encode-only `amf`/`videotoolbox`
backends — fall back to software decode, and that combination (full-CPU
decode running concurrently with the GPU/QSV/NVENC encode block) is the most
demanding thermally. smelt logs a `resource profile` warning whenever it
resolves (including on `--dry-run`, before any file is touched). For those
software-decoded files the fallback remedy is `--decode-threads N`, which
caps the decoder's own thread count (unlike `--ffmpeg-arg -threads N`, which
lands after `-i` and only constrains the encoder); it is omitted from the
command while hardware decode is active.

With hardware decode active, GPU memory becomes the constrained resource
instead: many concurrent 4K surfaces can exhaust VRAM (or hit NVDEC session
limits on consumer GeForce cards), which surfaces as per-file failures that
auto-retry in software — if that happens at scale, lower `--workers`.

For very long files, `--chunk-duration` (optionally with `--chunk-cooldown`)
bounds the *duration* of any single ffmpeg process instead of its intensity:
the file is cut into frame-accurate time ranges, each encoded in its own
process with a cool-down gap between them, and the pieces are joined with
audio and subtitles taken from the original. It needs roughly the output's
size in extra free space beside it while a file is in flight.

Beyond that, smelt has no CPU/thermal governor of its own, on any platform —
`--hwdecode`, `--decode-threads`, `--workers`, and `--chunk-duration` are the
levers smelt itself gives you;
everything past that is OS-level throttling, and which tool that means
depends on what you're running:

```bash
# systemd-based Linux only (cgroup-enforced, unlike CPU affinity + nice/ionice
# chained through a shell, which can silently fail to inherit across exec
# boundaries — verify with `taskset -p $$` inside the actual ffmpeg process
# if you go that route). Not applicable on non-systemd inits (e.g. Void's
# runit) or on Windows/macOS.
systemd-run --scope -p CPUQuota=50% --nice=10 \
  smelt transcode --src /mnt/media --decode-threads 2 --workers 1

# Lower scheduling + I/O priority only (no hard cap) — Linux only (ionice is
# util-linux; macOS has `nice` but no `ionice` equivalent)
nice -n 10 ionice -c2 -n7 smelt transcode --src /mnt/media --decode-threads 2

# macOS: `nice` only (no ionice equivalent)
nice -n 10 smelt transcode --src /mnt/media --decode-threads 2

# Windows: no direct nice/ionice equivalent; lower the process priority instead
start /low /wait smelt transcode --src D:\media --decode-threads 2
```

The `resource profile` warning itself leads with the applicable remedy
(remove `--hwdecode off`, or a note that the source isn't hw-decodable on the
resolved backend), then suggests `--decode-threads`/`--workers`
unconditionally, since those are the only levers guaranteed to exist
everywhere smelt runs; it adds the `systemd-run` example on top only when
`systemd-run` is actually found on `$PATH`.

If a run needs to be stopped, prefer `Ctrl-C`/`q` (in the TUI) or `SIGTERM`
over externally `SIGKILL`-ing the `smelt` process itself. smelt's own
cancellation path kills the in-flight ffmpeg child and then cleans up the
in-progress `.transcoded` partial in Go — but `SIGKILL` is not catchable, so
sending it straight to `smelt` (e.g. `pkill -9` on a whole process-group chain)
can end the Go process before that cleanup runs, leaving a stray partial file
behind (`smelt clean` finds and removes these). A hung ffmpeg child can also
occasionally outlive a first `SIGKILL` attempt (e.g. stuck in
`futex_do_wait`) and need a second, direct one.

---

## Planned / Under Consideration

The core tool targets straightforward container/codec transcoding. Complex
source material — Dolby Vision, HDR10(+), multi-layer/multi-track editorial
formats — has failure modes the simple ffmpeg pipeline doesn't handle: a
naive re-encode silently drops the DV RPU layer or otherwise degrades the
source. These are real gaps, not oversights, and they're intentionally out of
scope for now.

Ideas being considered for a later "surgical mode" — a separate,
explicitly-opted-into path for source-aware handling, distinct from the
default transcode flow:

- **Dolby Vision passthrough** — extract/inject RPU via `dovi_tool` around
  the encode (profile 8.1 today; others later) instead of dropping the layer.
- **HDR10+ dynamic metadata** — HDR10 static metadata (mastering display,
  MaxCLL/MaxFALL) and colour tags are already preserved on every transcode;
  HDR10+ per-scene dynamic metadata is not yet carried through.
- **Source-complexity detection** — probe for these cases up front and warn
  (or refuse) rather than silently producing a degraded file.
- Possible shape: a `--preserve-dv` / `--surgical` flag or a dedicated
  `smelt` subcommand that opts into the extra external-tool pipeline, kept
  separate from the default single-ffmpeg-invocation flow so the common case
  stays simple and dependency-light.

Nothing here is scheduled — this is a place to collect ideas before design
work starts.

---

## Documentation

| Document | Contents |
|---|---|
| [docs/CLI.md](docs/CLI.md) | Every command, every flag, exact `--help` output |
| [docs/CONFIG.md](docs/CONFIG.md) | `config.yaml` schema — every key, type, default, and example |
| [docs/TUI.md](docs/TUI.md) | TUI layout, panel descriptions, keybindings |
| [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | Internal package map and end-to-end data flow |
| [docs/CONTRIBUTING.md](docs/CONTRIBUTING.md) | Dev setup, test workflow, how to add a transcode profile |

---

## License

ISC — see [LICENSE](LICENSE).

---

## AI Disclosure

Initial project scaffolding generated using Claude Sonnet 4.6.
- `#84e9215` docs: add full API-first surface documentation and lock CLI
- `#6ce437f` feat: initial project scaffold

Community health files generated using Claude Sonnet 5 (Claude Code).
- `#910c157` docs: add code of conduct, PR template, and issue templates

Web dashboard (`ui/`) generated using Claude Opus 5.6 (Claude Code).
- `#ce3edce` feat(ui): add the web dashboard (#42)
- `#8e9c761` feat(ui): add height limit and keep-if-smaller controls (#49)
- `#62d8c08` feat(ui): add an option to leave the video as it is (#58)
