# smelt

[![CI](https://img.shields.io/github/actions/workflow/status/Raina-Hardik/smelt/ci.yml?branch=master&label=CI)](https://github.com/Raina-Hardik/smelt/actions)
[![Go Version](https://img.shields.io/github/go-mod/go-version/Raina-Hardik/smelt)](go.mod)
[![License: ISC](https://img.shields.io/badge/License-ISC-blue.svg)](LICENSE)
[![Release](https://img.shields.io/github/v/release/Raina-Hardik/smelt)](https://github.com/Raina-Hardik/smelt/releases/latest)

Shrink a media library to H.265 or AV1 with ffmpeg, on your GPU when there is
one. smelt is a single program with a command line, a terminal interface and a
web dashboard, and it can keep a library tidy on a schedule.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/dashboard-dark.webp">
  <img alt="The smelt dashboard: 75.9 GB saved, two programs running with per-file progress, recent runs and scheduled programs" src="docs/images/dashboard-light.webp">
</picture>

## Features

**Encoding**

- Uses NVENC, Quick Sync, VAAPI, AMF or VideoToolbox when a test encode shows it works, and software otherwise
- Transcodes several files at once, with live progress and clean cancellation
- `--max-height 1080` downscales only what is taller
- `--codec copy` removes audio and subtitle languages, or changes the container, without touching the video
- `--chunk-duration` splits long files up so that hardware which overheats can cool down between pieces

**Your files**

- `--inplace` replaces an original only after the new file has been checked
- `--only-if-smaller` keeps the original when an encode didn't shrink it, and doesn't try again
- Finished files are skipped, so any run can be repeated or scheduled
- HDR10 and HLG metadata, chapters, subtitles and embedded fonts are preserved
- Dolby Vision files are left alone unless you say otherwise
- `--skip-hardlinked` spares files that a torrent client is still seeding

**Automation**

- Rules such as "not H.265 and over 2 GB", by codec, size, resolution, bitrate, HDR or language
- Schedules, run history and logs in the dashboard, and a message to ntfy or Discord when a run fails
- `smelt watch` for a folder that keeps filling up, and `smelt workflow` for a plain shell script to run from cron
- A documented [REST API](api/openapi.yaml), which is what the dashboard uses

## Install

smelt needs `ffmpeg` and `ffprobe` 4.4 or newer on your `PATH`. The Docker image
includes them.

- **Docker:** `ghcr.io/raina-hardik/smelt:latest`, see [Docker](#docker)
- **Binary:** Linux, macOS and Windows builds are on the [releases page](https://github.com/Raina-Hardik/smelt/releases/latest)
- **Go 1.27 or newer:** `go install github.com/Raina-Hardik/smelt@latest`

<details>
<summary><code>go install</code> can't find the module, or installs an old version</summary>

`Raina-Hardik` is case-sensitive. Right after a release, the public Go module
proxy can also lag behind GitHub. Name the version you want, and let Go skip the
proxy if it has to:

```bash
GOPROXY=https://proxy.golang.org,direct go install github.com/Raina-Hardik/smelt@v0.27.0
```

</details>

### Platforms

- **Linux**, including Alpine: fully supported. This is what smelt is built and
  run on, and CI runs every test on Ubuntu and on Alpine.
- **macOS**: supported. CI runs the tests. `--max-temp` is Linux only.
- **Windows and the BSDs: best effort only.** They build and bug reports are
  welcome, but they are not a priority and some things work differently:
  - **Windows:** CI runs the tests. The dashboard's programs and `smelt
    workflow` scripts need `sh` on your `PATH` (Git for Windows includes one).
    Cancelling a run stops it at once, so partial files are left for `smelt
    clean`, and a run can't be picked up again after `smelt serve` restarts.
    `--max-temp` isn't available.
  - **FreeBSD, OpenBSD, NetBSD:** no prebuilt binaries and no CI beyond a build
    check; install with `go install`. `--hwaccel auto` encodes in software.

## Quick start

```bash
# Show what would happen, without touching anything
smelt transcode --src /mnt/media --dry-run

# Write H.265 copies next to the originals
smelt transcode --src /mnt/media --codec h265

# Replace the originals, but only where that saves space
smelt transcode --src /mnt/media --codec h265 --inplace --only-if-smaller

# Keep only English audio and subtitles, leaving the video as it is
smelt transcode --src /mnt/media --codec copy --audio-lang eng --sub-lang eng --inplace

# Use a ready-made set of flags; `smelt profiles` lists them
smelt transcode --src /mnt/media --profile archive

# Pick settings and watch progress in the terminal
smelt tui --src /mnt/media

# Open the dashboard at http://127.0.0.1:7700
smelt serve
```

`--inplace` cannot be undone. It asks before it starts, unless you pass `-y`.
Every command and flag is in [docs/CLI.md](docs/CLI.md).

## Dashboard

`smelt serve` runs the dashboard. A program there is a folder, a list of rules
and an optional schedule. Each file gets the first rule that matches it, and
files that match no rule are left alone.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/rules-dark.webp">
  <img alt="A rule in the program editor: if the video codec is not H.265 and the file is over 2 GB, transcode to H.265 at most 1080 pixels high, keeping only smaller files and replacing the originals" src="docs/images/rules-light.webp">
</picture>

Every run keeps its file list and log, so a failure is easy to track down.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/run-dark.webp">
  <img alt="A finished run with one failed file, the reason it failed, and the run log" src="docs/images/run-light.webp">
</picture>

**From other devices:** anyone who can use the dashboard can run commands as the
user running smelt, so listening beyond this machine needs a token of at least
16 characters:

```bash
export SMELT_API_TOKEN=$(openssl rand -hex 32)
smelt serve --addr 0.0.0.0:7700
```

The connection is plain HTTP. Use a VPN or a TLS proxy on networks you don't
trust.

**Failure messages:** set `SMELT_NOTIFY_URL` to an ntfy topic, a Discord webhook
or any address that accepts a JSON POST.

## Docker

Images for `linux/amd64` and `linux/arm64` are published with every release.
[`docker-compose.yml`](docker-compose.yml) runs the dashboard. Mount your media
folder in it, then:

```bash
echo "SMELT_API_TOKEN=$(openssl rand -hex 32)" >> .env
mkdir -p data
SMELT_UID=$(id -u) SMELT_GID=$(id -g) docker compose up -d
```

Or run a single command:

```bash
docker run --rm --user "$(id -u):$(id -g)" -v /mnt/media:/media \
    ghcr.io/raina-hardik/smelt:latest transcode --src /media --codec h265
```

**Intel GPUs** work in the `linux/amd64` image: add `--device /dev/dri`. If the
device isn't readable by everyone, also add its group with
`--group-add "$(stat -c %g /dev/dri/renderD128)"`. AMD and NVIDIA drivers are not
included. Without a usable GPU, smelt encodes in software.

## Configuration

Most flags can also be set in `config.yaml` or through a `SMELT_` environment
variable. Flags win over the environment, which wins over the file. `smelt config
init` writes a commented starter file.

```yaml
transcode:
  src: /mnt/media
  codec: h265
  only_if_smaller: true

profiles:
  hevc-1080p:          # smelt transcode --profile hevc-1080p
    codec: h265
    crf: 22
    max_height: 1080
```

See [docs/CONFIG.md](docs/CONFIG.md) for every key. If encoding makes your
machine too hot or slow, see [docs/HARDWARE.md](docs/HARDWARE.md).

## Planned / Under Consideration

Dolby Vision layers and HDR10+ per-scene metadata don't survive a re-encode yet.
A separate, opt-in mode that carries them over with tools such as `dovi_tool` is
an idea, not a schedule. Encoding across several machines and multiple user
accounts are out of scope.

## Documentation

| Document | Contents |
|---|---|
| [docs/CLI.md](docs/CLI.md) | Every command and flag |
| [docs/CONFIG.md](docs/CONFIG.md) | Every `config.yaml` key |
| [docs/WORKFLOW.md](docs/WORKFLOW.md) | Rules, programs and generated scripts |
| [docs/TUI.md](docs/TUI.md) | The terminal interface and its keys |
| [docs/HARDWARE.md](docs/HARDWARE.md) | Keeping laptops and small servers cool |
| [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | How the code fits together |
| [docs/CONTRIBUTING.md](docs/CONTRIBUTING.md) | Development setup and tests |

## License

ISC, see [LICENSE](LICENSE).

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
