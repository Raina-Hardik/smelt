# smelt Configuration Reference

smelt uses a single YAML config file. Run `smelt config init` to generate a
fully annotated starter.

---

## File Discovery

smelt searches for a config file in this order:

1. Path given by `--config` (if provided)
2. `./config.yaml` (current working directory)
3. Platform config directory:
   - **Linux** — `$XDG_CONFIG_HOME/smelt/config.yaml` (default `~/.config/smelt/config.yaml`)
   - **macOS** — `~/Library/Application Support/smelt/config.yaml`
   - **Windows** — `%LocalAppData%\smelt\config.yaml`
   - then the system-wide XDG directories: `$XDG_CONFIG_DIRS` (default `/etc/xdg/smelt/config.yaml` on Linux, `%ProgramData%` and `%AppData%` on Windows)

   `XDG_CONFIG_HOME` is respected on every platform

If no file is found, built-in defaults apply. No error is raised.

---

## Schema

```yaml
smelt:
  workers: 4                  # int    — parallel ffmpeg jobs; 0 = runtime.NumCPU()
  log_level: info             # string — debug | info | warn | error
  log_format: auto            # string — auto | json | pretty
  db: ""                      # string — SQLite history DB path; "" = $XDG_DATA_HOME/smelt/history.db
  assume_yes: false           # bool   — skip confirmation prompts (-y)
  run_id: ""                  # string — tracked run to record against (set by generated scripts)

transcode:
  src: ""                     # string   — source directory path (required)
  ext: [mkv, mp4, avi]        # []string — extensions to match, no leading dot
  codec: h265                 # string   — h264 | h265 | av1 | vp9 | copy
  crf: 23                     # int      — constant rate factor, 0–51
  preset: medium              # string   — encoding preset (normalized per encoder)
  hwaccel: auto               # string   — auto | none | nvenc | qsv | vaapi | amf | videotoolbox
  hwdecode: auto              # string   — auto | off; hw decode on the encoder's device when probed decodable
  audio_codec: copy           # string   — copy | aac | opus | mp3 | ac3 | flac
  audio_bitrate: ""           # string   — e.g. 192k; only when re-encoding audio
  subs: copy                  # string   — copy | drop (subtitle stream handling)
  audio_lang: []              # list     — keep only audio in these languages (empty = all)
  sub_lang: []                # list     — keep only subtitles in these languages (empty = all)
  max_height: 0               # int      — downscale taller video to this height (0 = never)
  only_if_smaller: false      # bool     — discard an encode that is not smaller than its original
  inplace: false              # bool     — replace original after successful transcode
  skip_hardlinked: false      # bool     — with inplace, skip hardlinked files
  skip_source_codecs: []      # []string — skip files already in these codecs (e.g. [av1])
  force: false                # bool     — re-transcode even when already up to date
  to: ""                      # string   — target container (mp4|mkv|webm|…); empty keeps source
  output_dir: ""              # string   — redirect output here; empty = alongside source
  suffix: ".smelt"            # string   — output filename suffix (alongside source)
  decode_threads: 0           # int      — cap decoder thread count; 0 = ffmpeg default
  chunk_duration: 0           # duration — split sources into ~this-long segments (e.g. 10m); 0 = off
  chunk_cooldown: 0           # duration — pause between segments (e.g. 30s)
  max_temp: off               # string   — off | auto | 50-95 °C; slow down to stay below it (Linux)
  allow_hdr_loss: false       # bool     — transcode Dolby Vision sources even though the DV layer is lost
  keep_dynamic_hdr: false     # bool     — keep Dolby Vision and HDR10+ metadata through the re-encode
  profile: ""                 # string   — named profile to apply (see profiles below)
  ffmpeg_args: []             # []string — raw ffmpeg arguments, one token per item
  dry_run: false              # bool     — print the plan without transcoding (transcode, watch)

serve:
  addr: 127.0.0.1:7700        # string   — listen address
  scripts_dir: ""             # string   — program scripts and run logs; "" = scripts/ next to the DB
  max_files: 0                # int      — files at once across all programs; 0 = no limit
  token_file: ""              # string   — read the API token from this file
  no_auth: false              # bool     — allow listening beyond loopback without a token
  notify_on: failure          # string   — failure | always
  notify_format: auto         # string   — auto | ntfy | discord | json

watch:
  interval: 5m                # duration — how often to rescan transcode.src
  once: false                 # bool     — run one pass and exit
  name: watch                 # string   — run name recorded in the history DB

history:
  limit: 20                   # int      — records to show
  failed: false               # bool     — show only failed transcodes

clean:
  dry_run: false              # bool     — list leftovers without deleting them

workflow:
  out: ""                     # string   — write the script here; "" = stdout
  name: ""                    # string   — workflow name
  schedule: ""                # string   — cron expression (needs out)
  rules: []                   # []string — rules in manifest syntax, first match wins

each:
  name: ""                    # string   — run name recorded in the history DB

next:
  worker: "1"                 # string   — name of the calling worker
  limit: 0                    # int      — wait while this many files are in progress; 0 = no limit

# Profiles: preconfigured flag sets applied with `smelt transcode --profile <name>`.
# Built-in profiles (web, web-hevc, archive, av1, mobile) ship in the binary and
# need no config. Defining a profile here of the same name overrides the built-in
# field-by-field; a new name adds a profile. Run `smelt profiles` to list them.
profiles:
  # Customise a built-in: keep web's audio/container/faststart, bump quality.
  web:
    crf: 20
  # A brand-new profile of your own.
  hevc-1080p:
    codec: h265
    crf: 22
    preset: slow
    audio_codec: aac
    audio_bitrate: 160k
    to: mkv
    max_height: 1080
```

---

## Profiles

A **profile** is a composable, preconfigured set of `smelt transcode` flags —
and nothing more. `--profile <name>` expands to that flag set; explicit flags on
the command line compose with and override it. Everything a profile encodes is
expressible from the CLI alone, so a profile can never introduce behaviour the
`--help` screen can't describe.

**Built-in profiles** ship in the binary and work with no config file:

| Profile | Expands to |
|---|---|
| `web` | `--codec h264 --crf 23 --preset fast --audio-codec aac --audio-bitrate 160k --to mp4 --ffmpeg-arg -movflags --ffmpeg-arg +faststart` |
| `web-hevc` | `--codec h265 --crf 26 --preset medium --audio-codec aac --audio-bitrate 160k --to mp4 --ffmpeg-arg -tag:v --ffmpeg-arg hvc1 --ffmpeg-arg -movflags --ffmpeg-arg +faststart` |
| `archive` | `--codec h265 --crf 18 --preset slow --audio-codec copy` |
| `av1` | `--codec av1 --crf 30 --preset slow --audio-codec opus --audio-bitrate 128k` |
| `mobile` | `--codec h264 --crf 26 --preset fast --audio-codec aac --audio-bitrate 96k --to mp4 --max-height 720 --ffmpeg-arg -movflags --ffmpeg-arg +faststart` |

Run `smelt profiles` to list every available profile (built-in and configured)
and `smelt profiles show <name>` to print the exact flags one expands to. With
shell completion installed (`smelt completion`), `--profile` and `smelt profiles
show` tab-complete profile names.

**User-defined profiles** live under the `profiles` section of `config.yaml`.
Each key mirrors a `transcode.*` key:

| Profile key | Maps to flag | Notes |
|---|---|---|
| `codec` | `--codec` | |
| `crf` | `--crf` | |
| `preset` | `--preset` | |
| `audio_codec` | `--audio-codec` | |
| `audio_bitrate` | `--audio-bitrate` | |
| `to` | `--to` | container-changing; conflicts with `--inplace` |
| `subs` | `--subs` | |
| `extra_args` | `--ffmpeg-arg` (repeatable) | prepended before any CLI `--ffmpeg-arg` |
| `description` | _(shown in `smelt profiles`)_ | optional |

Any key omitted from a profile is left unset — it does not override an explicit
flag or the built-in default. A profile of the same **name** as a built-in
overrides it **field-by-field**: keys you set win, keys you omit fall through to
the built-in (except `extra_args`, which replaces the built-in list wholesale).

**Precedence** (highest wins): explicit CLI flag → env var → profile → built-in
default.

**`--inplace` interaction:** a profile that sets `to` (`web`, `web-hevc`,
`mobile`, or your own with `to:`) is mutually exclusive with `--inplace`. Clear
it on the command line with `--to ""` if you must encode in place.

---

## Key Reference

### `smelt` section

Controls global runtime behaviour.

#### `smelt.workers`

| Attribute | Value |
|---|---|
| Type | `int` |
| Default | `0` (resolved to `runtime.NumCPU()` at startup) |
| CLI flag | `--workers` |
| Env var | `SMELT_WORKERS` |

Maximum number of ffmpeg processes that may run simultaneously. A value of `0`
automatically uses all logical CPU cores. Set a lower value on machines shared
with other workloads.

```yaml
smelt:
  workers: 4
```

#### `smelt.log_level`

| Attribute | Value |
|---|---|
| Type | `string` |
| Default | `info` |
| Valid values | `debug` \| `info` \| `warn` \| `error` |
| CLI flag | `--log-level` |
| Env var | `SMELT_LOG_LEVEL` |

Controls log verbosity. `debug` emits per-file progress on every ffmpeg progress
report; `error` shows only failures.

```yaml
smelt:
  log_level: debug
```

#### `smelt.log_format`

| Attribute | Value |
|---|---|
| Type | `string` |
| Default | `auto` |
| Valid values | `auto` \| `json` \| `pretty` |
| CLI flag | `--log-format` |
| Env var | `SMELT_LOG_FORMAT` |

`auto` selects `pretty` (colorized, human-readable) when stderr is a TTY, and
`json` (newline-delimited JSON objects) otherwise. Logs are written to stderr;
use `json` explicitly when piping to log aggregators.

```yaml
smelt:
  log_format: json
```

#### `smelt.db`

| Attribute | Value |
|---|---|
| Type | `string` |
| Default | Platform data directory — see below |
| CLI flag | `--db` |
| Env var | `SMELT_DB` |

Path to the SQLite history database. Every completed transcode (success or
failure) is recorded here with timestamps, encoder settings, elapsed time, and
file sizes. Used by `smelt history` and for fast skip detection on `--inplace`
re-runs (avoids re-probing files whose mtime hasn't changed). Set to `""` to
disable history recording entirely.

Default path per platform (respects `$XDG_DATA_HOME` on all platforms):

| Platform | Default path |
|---|---|
| Linux | `$XDG_DATA_HOME/smelt/history.db` → `~/.local/share/smelt/history.db` |
| macOS | `~/Library/Application Support/smelt/history.db` |
| Windows | `%LocalAppData%\smelt\history.db` |

```yaml
smelt:
  db: /mnt/media/.smelt-history.db
```

#### `smelt.assume_yes`

| Attribute | Value |
|---|---|
| Type | `bool` |
| Default | `false` |
| CLI flag | `-y`, `--assume-yes` |
| Env var | `SMELT_ASSUME_YES` |

Skip every confirmation prompt, such as the one before `--inplace` replaces
originals or `smelt clean` deletes leftovers. For scripts and services with
nobody to answer.

#### `smelt.run_id`

| Attribute | Value |
|---|---|
| Type | `string` |
| Default | `""` |
| CLI flag | `--run-id` |
| Env var | `SMELT_RUN_ID` |

The tracked run that `each`, `next`, `do` and `finish-run` record against.
Generated scripts set it, and `smelt serve` exports `SMELT_RUN_ID` to the
scripts it starts. Leave it unset for ordinary use.

---

### `transcode` section

Controls how files are discovered and how ffmpeg is invoked.

#### `transcode.src`

| Attribute | Value |
|---|---|
| Type | `string` |
| Default | `.` (current directory) |
| CLI flag | `--src` |
| Env var | `SMELT_SRC` |

Root directory for the recursive media scan. All subdirectories are walked.
Symlinks are not followed.

```yaml
transcode:
  src: /mnt/media/library
```

#### `transcode.ext`

| Attribute | Value |
|---|---|
| Type | `[]string` |
| Default | `[mkv, mp4, avi]` |
| CLI flag | `--ext` |
| Env var | `SMELT_EXT` |

File extensions to include in the scan. Case-insensitive. Leading dots are
stripped automatically, so `mkv` and `.mkv` are equivalent. `SMELT_EXT` (a flat
env var, unlike the YAML list) takes a comma-separated string, e.g.
`SMELT_EXT=mkv,mp4,avi`.

```yaml
transcode:
  ext: [mkv, mp4, avi, mov, wmv]
```

#### `transcode.codec`

| Attribute | Value |
|---|---|
| Type | `string` |
| Default | `h265` |
| Valid values | `h264` \| `h265` \| `av1` \| `vp9` \| `copy` (leave the video untouched) |
| CLI flag | `--codec` |
| Env var | `SMELT_CODEC` |

Target video codec. smelt maps these aliases to the correct ffmpeg encoder:

| Alias | ffmpeg encoder |
|---|---|
| `h264` / `avc` | `libx264` |
| `h265` / `hevc` | `libx265` |
| `av1` | `libsvtav1` |
| `vp9` | `libvpx-vp9` |

Any other value is passed directly to ffmpeg's `-c:v` argument.

```yaml
transcode:
  codec: h265
```

#### `transcode.crf`

| Attribute | Value |
|---|---|
| Type | `int` |
| Default | `23` |
| Range | `0–51` |
| CLI flag | `--crf` |
| Env var | `SMELT_CRF` |

Constant Rate Factor. Controls the trade-off between quality and file size.
Lower values produce larger, higher-quality files. Typical ranges:

| Quality | CRF range |
|---|---|
| Lossless | `0` |
| High | `18–22` |
| Good (default) | `23–28` |
| Acceptable | `29–35` |
| Small/low | `36–51` |

```yaml
transcode:
  crf: 18
```

#### `transcode.preset`

| Attribute | Value |
|---|---|
| Type | `string` |
| Default | `medium` |
| CLI flag | `--preset` |
| Env var | `SMELT_PRESET` |

Encoding preset (speed vs. size at a given CRF). x264/x265 presets, fastest to
slowest: `ultrafast`, `superfast`, `veryfast`, `faster`, `fast`, `medium`,
`slow`, `slower`, `veryslow`. The value is **normalized into the resolved
encoder's namespace** so it never breaks a hardware encode: NVENC → `fast`/
`medium`/`slow` (or pass `p1`–`p7`), QSV → `veryfast`…`veryslow`, SVT-AV1 → a
number `0`–`13`. Ignored for VP9/VAAPI/AMF/VideoToolbox.

```yaml
transcode:
  preset: slow
```

#### `transcode.hwaccel`

| Attribute | Value |
|---|---|
| Type | `string` |
| Default | `auto` |
| Valid values | `auto` \| `none` \| `nvenc` \| `qsv` \| `vaapi` \| `amf` \| `videotoolbox` |
| CLI flag | `--hwaccel` |
| Env var | `SMELT_HWACCEL` |

Hardware-accelerated encoding. `auto` *functionally probes* for a usable GPU
encoder for the target codec (running a tiny test encode — compiled-in is not
enough) and falls back to software; `none` forces software. An explicit backend
that turns out unusable also falls back. The chosen encoder is logged at start.

When a hardware encoder resolves on `nvenc`, `qsv`, or `vaapi`, decode also
runs on that *same device* for every file a per-file probe confirms is
hardware-decodable there (see `transcode.hwdecode`), keeping the whole video
pipeline in device memory. Files that aren't hardware-decodable — or all
files with `hwdecode: off` — decode in software, and smelt logs a
resource-profile warning for that combination: full-CPU decode running
concurrently with the GPU/QSV/NVENC encode block is the most thermally
demanding split on constrained hardware (this also fires on `--dry-run`,
before any file is touched). Use `decode_threads` to cap the software-decode
side, and see
[Running politely on constrained hardware](HARDWARE.md)
for OS-level throttling. `amf` and `videotoolbox` are encode-only backends:
decode is always software there this release.

```yaml
transcode:
  hwaccel: auto
```

#### `transcode.hwdecode`

| Attribute | Value |
|---|---|
| Type | `string` |
| Default | `auto` |
| Valid values | `auto` \| `off` |
| CLI flag | `--hwdecode` |
| Env var | `SMELT_HWDECODE` |

Hardware-accelerated decoding, on the *same device* as the resolved hardware
encoder — never a second GPU; frames never cross a device boundary. `auto`
decodes a file in hardware when a functional probe against the actual file
confirms the device can decode it; the result is cached per source shape
(codec × profile × pixel format), so identically-shaped libraries pay for one
~1 s probe. A file whose shape the device can't decode falls back to software
decode silently (debug-logged once per shape). No value *forces* hardware
decode; `off` disables it entirely.

If ffmpeg fails while hardware decode is active, the file is retried exactly
once with software decode before being counted as failed, and the cached probe
result for that shape is evicted. 10-bit sources use the hardware pipeline
only when the device can also encode `main10` (probed); otherwise the whole
file takes the software pipeline rather than being silently flattened to
8-bit. Has no effect with a software encoder, or on the encode-only
`amf`/`videotoolbox` backends.

```yaml
transcode:
  hwdecode: auto
```

#### `transcode.audio_codec`

| Attribute | Value |
|---|---|
| Type | `string` |
| Default | `copy` |
| Valid values | `copy` \| `aac` \| `opus` \| `mp3` \| `ac3` \| `flac` |
| CLI flag | `--audio-codec` |
| Env var | `SMELT_AUDIO_CODEC` |

`copy` stream-copies the audio untouched (no re-encode). Any other value
re-encodes (`opus` → `libopus`, `mp3` → `libmp3lame`, etc.).

```yaml
transcode:
  audio_codec: copy
```

#### `transcode.audio_bitrate`

| Attribute | Value |
|---|---|
| Type | `string` |
| Default | `""` (encoder default) |
| CLI flag | `--audio-bitrate` |
| Env var | `SMELT_AUDIO_BITRATE` |

Target audio bitrate when re-encoding, e.g. `192k`. Ignored when
`audio_codec: copy`.

```yaml
transcode:
  audio_bitrate: 192k
```

#### `transcode.subs`

| Attribute | Value |
|---|---|
| Type | `string` |
| Default | `copy` |
| Valid values | `copy` \| `drop` |
| CLI flag | `--subs` |
| Env var | `SMELT_SUBS` |

Subtitle stream handling. `copy` preserves all subtitle tracks from the source
(the default, so embedded subtitles survive transcoding). `drop` strips all
subtitle streams from the output (equivalent to `-sn` in ffmpeg). Note: when
using `--to mp4`, some subtitle codecs (e.g. PGS, ASS) are not supported by the
MP4 muxer — use `subs: drop` to avoid mux errors.

```yaml
transcode:
  subs: copy
```

#### `transcode.audio_lang` / `transcode.sub_lang`

Keep only audio or subtitle tracks in the listed languages. Two- and
three-letter codes both work. Untagged tracks are kept, and if no audio track
matches, all audio is kept.

| | |
|---|---|
| Type | list of strings |
| Default | `[]` (keep all) |
| CLI flag | `--audio-lang`, `--sub-lang` |

```yaml
transcode:
  audio_lang: [eng, jpn]
  sub_lang: [eng]
```

#### `transcode.max_height`

| | |
|---|---|
| Type | int |
| Default | `0` (keep the source size) |
| CLI flag | `--max-height` |
| Env var | `SMELT_MAX_HEIGHT` |

Downscale video taller than this to this height, keeping the aspect ratio.
Shorter video is never enlarged. With `inplace`, taller files are re-encoded
even if they are already in the target codec. Cannot be combined with a `-vf`
or `-filter:v` ffmpeg argument.

#### `transcode.only_if_smaller`

| | |
|---|---|
| Type | bool |
| Default | `false` |
| CLI flag | `--only-if-smaller` |
| Env var | `SMELT_ONLY_IF_SMALLER` |

Keep a new file only if it is smaller than its original. Otherwise the new file
is discarded and the original is left untouched. The history DB remembers this
so scheduled runs don't repeat the encode; `force: true` retries.

#### `transcode.skip_source_codecs`

| Attribute | Value |
|---|---|
| Type | `[]string` |
| Default | `[]` (skip nothing) |
| CLI flag | `--skip-source-codec` (repeatable) |
| Env var | `SMELT_SKIP_SOURCE_CODEC` |

Skip files whose current video codec matches any entry in this list. Accepts the
same aliases as `transcode.codec` (`h264`, `h265`, `av1`, `vp9`) as well as raw
ffprobe codec names (`hevc`, `h264`, `av1`). Useful for protecting
already-optimal files from being downgraded. `SMELT_SKIP_SOURCE_CODEC` (a flat
env var, unlike the YAML list) takes a comma-separated string, e.g.
`SMELT_SKIP_SOURCE_CODEC=av1,h265`.

```yaml
transcode:
  skip_source_codecs: [av1]    # never re-encode files that are already AV1
```

#### `transcode.inplace`

| Attribute | Value |
|---|---|
| Type | `bool` |
| Default | `false` |
| CLI flag | `--inplace` |
| Env var | `SMELT_INPLACE` |

When `true`, atomically replaces the original file with the transcoded output
after a successful ffmpeg exit **and** a sanity check of the new file: it must
be non-empty, readable by `ffprobe`, contain a video stream, and (when both
durations are known) match the source's duration to within 2 s or 2%. If the
check fails the original is left untouched and the file is reported as failed.
The original is **unrecoverable** after a successful replace. Consider
combining with a `--dry-run` pass first.

Symlinked files are **skipped** in this mode (replacing a link would turn it
into a regular file and encode its target a second time); transcode the
link's target instead. Hardlinked files are replaced unless `skip_hardlinked`
is set, which breaks the hardlink.

Files **already in the target codec are skipped** (probed with `ffprobe`),
making in-place runs idempotent. Override with `force: true`.

```yaml
transcode:
  inplace: false
```

#### `transcode.skip_hardlinked`

| Attribute | Value |
|---|---|
| Type | `bool` |
| Default | `false` |
| CLI flag | `--skip-hardlinked` |
| Env var | `SMELT_SKIP_HARDLINKED` |

With `inplace: true`, skip files whose hardlink count is greater than one.
Transcoding replaces the inode, which breaks the hardlink (e.g. to a torrent
client's copy) and doubles disk usage — useful for ARR/seedbox setups. No effect
without `inplace`. Overridden by `force`.

```yaml
transcode:
  skip_hardlinked: true
```

#### `transcode.force`

| Attribute | Value |
|---|---|
| Type | `bool` |
| Default | `false` |
| CLI flag | `--force` |
| Env var | `SMELT_FORCE` |

Re-transcode even when a file is already up to date. Disables all skipping:
normal runs otherwise skip existing outputs (and smelt's own `<suffix>` files);
in-place runs otherwise skip files already in the target codec.

```yaml
transcode:
  force: false
```

#### `transcode.to`

| Attribute | Value |
|---|---|
| Type | `string` |
| Default | `""` (keep source container) |
| CLI flag | `--to` |
| Env var | `SMELT_TO` |

Target output container/format, e.g. `mp4`, `mkv`, `webm`. Changes only the
container (extension/muxer), not the codec. For mp4 it adds `+faststart` and tags
HEVC as `hvc1`. Mutually exclusive with `inplace`.

```yaml
transcode:
  to: mp4
```

#### `transcode.output_dir`

| Attribute | Value |
|---|---|
| Type | `string` |
| Default | `""` (alongside source) |
| CLI flag | `--output-dir` |
| Env var | `SMELT_OUTPUT_DIR` |

When set, all output files are written into this directory, preserving the
relative path structure from `transcode.src`. The directory must already exist.
Mutually exclusive with `inplace: true`.

```yaml
transcode:
  output_dir: /mnt/transcoded
```

#### `transcode.suffix`

| Attribute | Value |
|---|---|
| Type | `string` |
| Default | `.smelt` |
| CLI flag | `--suffix` |
| Env var | `SMELT_SUFFIX` |

Filename suffix for outputs written alongside the source (`<name><suffix><ext>`),
e.g. `movie.smelt.mkv`. Ignored for `inplace` and `output_dir`. (During encoding
ffmpeg writes to a transient `<name>.transcoded<ext>`, which is renamed to the
final name on success and deleted on any failure.)

```yaml
transcode:
  suffix: .smelt
```

#### `transcode.decode_threads`

| Attribute | Value |
|---|---|
| Type | `int` |
| Default | `0` (ffmpeg default) |
| CLI flag | `--decode-threads` |
| Env var | `SMELT_DECODE_THREADS` |

Caps ffmpeg's decoder thread count. Emitted as a global `-threads N` *before*
`-i`, so it constrains decode specifically — `extra_args`/`--ffmpeg-arg`
options land after `-i` and only affect the encoder. Useful for large
software-decoded sources (e.g. 10-bit 4K HEVC) run alongside a hardware
encoder backend, where decode is otherwise uncapped. While hardware decode is
active for a file (see `transcode.hwdecode`), `-threads` is omitted from the
command; the cap still applies on every software-decode path (opt-out,
un-decodable sources, and the automatic retry). See the `hwaccel`
resource-profile warning above.

```yaml
transcode:
  decode_threads: 4
```

#### `transcode.chunk_duration`

| Attribute | Value |
|---|---|
| Type | `duration` (e.g. `10m`, `90s`) |
| Default | `0` (off) |
| CLI flag | `--chunk-duration` |
| Env var | `SMELT_CHUNK_DURATION` |

Splits each source into time ranges of about this length, encodes each range
in its own ffmpeg process, then joins them. It bounds the *duration* of any
single ffmpeg process — aimed at thermally limited hardware — and complements
`decode_threads`/`workers`, which cap how hard ffmpeg runs. Minimum `10s`;
sources shorter than twice the chunk length are encoded in one pass.

How it works: the source's frame timestamps are read once (demux only, no
decode) and chunk boundaries are placed midway between two real frames, so no
frame sits on a cut. Each range is read from the original with `-ss`/`-t` and
encoded video-only with the run's normal video settings. Cuts are decoded, not
stream-copied, so they are frame-accurate — copying at keyframes would drop the
leading B-frames of every open-GOP segment. The encoded chunks are then
concatenated, with each chunk's duration taken from the source timestamps so
seams land exactly where the source's frames were, and audio and subtitles
taken from the original file, so audio is processed once, with no seams.
Global metadata, chapters and the video's start offset are carried over from the
original, and HDR10 colour tags and metadata are preserved.

Every chunk is **verified**: it must contain exactly the number of frames the
source has in that range. Hardware decoders do not always honour a seek
exactly — Intel QSV returns extra frames — so a miscounted chunk is redone with
software decode (and the rest of that file stays on software decode, with a
warning). If software decode still disagrees, the file is encoded in a single
pass instead; a wrong chunk is never joined into the output.

`extra_args` are split by purpose. Video-encode arguments (`-vf scale=…`,
`-x265-params`, `-pix_fmt`, …) apply to every chunk; container, metadata and
audio/subtitle arguments (`-metadata`, `-movflags`, `-disposition`, `-b:a`,
`-af`, `-tag:v`, …) are applied once, in the final join, exactly as in a single
pass. Arguments that change the timeline or stream selection (`-ss`, `-t`,
`-to`, `-r`, `-map`, `-filter_complex`, `fps`/`trim`/`setpts` filters, …) cannot
be applied per chunk, so smelt warns and encodes that run in a single pass
instead of producing a different file.

**Resume.** Chunks live in `<name>.transcoded.<ext>.chunks` next to the output
(so sources that share a base name never share a directory) and need roughly
the output's size in extra free space. If a run is interrupted — Ctrl-C,
SIGTERM, a crash — after at least one chunk has finished, the directory is
kept, and the next run of the same file with the same video settings resumes
from the finished chunks. A fingerprint of the source file (size and mtime),
the video settings and the chunk plan guards this: change the file, the codec,
the CRF, the preset, or a video argument and the old chunks are discarded.
Audio, subtitle and container settings do not affect chunks and do not
invalidate them. The directory is removed on success and on any other failure.
`smelt clean` removes leftovers, but only directories containing smelt's
`.smelt-chunks` marker file.

```yaml
transcode:
  chunk_duration: 10m
  chunk_cooldown: 30s
```

#### `transcode.chunk_cooldown`

| Attribute | Value |
|---|---|
| Type | `duration` |
| Default | `0` |
| CLI flag | `--chunk-cooldown` |
| Env var | `SMELT_CHUNK_COOLDOWN` |

Pause between consecutive segments when `chunk_duration` is set, letting the
hardware cool down. No pause follows the last segment. Has no effect when
chunking is off.

#### `transcode.max_temp`

| Attribute | Value |
|---|---|
| Type | `string` |
| Default | `off` |
| CLI flag | `--max-temp` |
| Env var | `SMELT_MAX_TEMP` |

Keeps the CPU and GPU at or below a temperature: `auto`, or `50` to `95` °C. See
[Keep it cool with `--max-temp`](HARDWARE.md#keep-it-cool-with---max-temp).
Linux only; a limit that cannot be enforced is an error.

```yaml
transcode:
  max_temp: auto
```

#### `transcode.ffmpeg_args`

| Attribute | Value |
|---|---|
| Type | `[]string` |
| Default | `[]` |
| CLI flag | `--ffmpeg-arg` (repeatable) |
| Env var | none |

Raw ffmpeg arguments passed through verbatim, appended after all computed
flags (so they can override them). Combines with a profile's own `extra_args`:
profile args come first, `--ffmpeg-arg`/this key refine or append after — see
[Profiles](#profiles-section).

```yaml
transcode:
  ffmpeg_args: ["-vf", "scale=1280:-2"]
```

#### `transcode.allow_hdr_loss`

| Attribute | Value |
|---|---|
| Type | `bool` |
| Default | `false` |
| CLI flag | `--i-know-this-drops-hdr` |
| Env var | `SMELT_ALLOW_HDR_LOSS` |

Transcode Dolby Vision sources even though a plain re-encode drops the Dolby
Vision layer, leaving its HDR10 or SDR base. Without it (or
`keep_dynamic_hdr`), those files are excluded from the plan and counted as
`blocked`, separately from `skipped`. With `keep_dynamic_hdr`, it lets
through the files whose metadata can't be kept, re-encoded without it. It does
not affect HDR10: colour tags and static metadata (mastering display,
MaxCLL/MaxFALL) are preserved on every transcode. HDR10+ sources are not
blocked: they keep HDR10 and lose only the dynamic metadata, unless
`keep_dynamic_hdr` keeps it.

```yaml
transcode:
  allow_hdr_loss: true
```

#### `transcode.keep_dynamic_hdr`

| Attribute | Value |
|---|---|
| Type | `bool` |
| Default | `false` |
| CLI flag | `--keep-dynamic-hdr` |
| Env var | `SMELT_KEEP_DYNAMIC_HDR` |

Keep Dolby Vision and HDR10+ metadata through the re-encode. After encoding a
file that carries it, smelt copies the metadata from the source into the new
stream, frame by frame, and checks the result before it replaces anything.
This works with every h265 encoder, hardware ones included. See
[CLI.md](CLI.md#keeping-dolby-vision-and-hdr10) for the requirements and what
can't be kept.

```yaml
transcode:
  codec: h265
  keep_dynamic_hdr: true
```

#### `transcode.profile`

| Attribute | Value |
|---|---|
| Type | `string` |
| Default | `""` |
| CLI flag | `--profile` |
| Env var | `SMELT_PROFILE` |

Named profile to apply, built-in or from the [`profiles` section](#profiles-section).
Other `transcode` keys and flags still override what it sets.

#### `transcode.dry_run`

| Attribute | Value |
|---|---|
| Type | `bool` |
| Default | `false` |
| CLI flag | `--dry-run` (`smelt transcode`, `smelt watch`) |
| Env var | `SMELT_DRY_RUN` |

Print the plan without transcoding anything. `smelt clean` has its own
[`clean.dry_run`](#command-sections).

---

### Command sections

Every other flag is read through the same config too, from a section named
after its command. They follow the same [precedence](#precedence): a flag beats
its env var, which beats config.yaml. See [CLI.md](CLI.md) for what each flag
does.

`serve` — `smelt serve`:

| Key | Type | Default | CLI flag | Env var |
|---|---|---|---|---|
| `serve.addr` | string | `127.0.0.1:7700` | `--addr` | `SMELT_SERVE_ADDR` |
| `serve.scripts_dir` | string | `scripts/` next to the DB | `--scripts-dir` | `SMELT_SERVE_SCRIPTS_DIR` |
| `serve.max_files` | int | `0` | `--max-files` | `SMELT_SERVE_MAX_FILES` |
| `serve.token_file` | string | `""` | `--token-file` | `SMELT_SERVE_TOKEN_FILE` |
| `serve.no_auth` | bool | `false` | `--no-auth` | `SMELT_SERVE_NO_AUTH` |
| `serve.notify_on` | string | `failure` | `--notify-on` | `SMELT_SERVE_NOTIFY_ON` |
| `serve.notify_format` | string | `auto` | `--notify-format` | `SMELT_SERVE_NOTIFY_FORMAT` |

The API token and the notify URL are secrets, so they have no key: set
`SMELT_API_TOKEN` (or `serve.token_file`) and `SMELT_NOTIFY_URL`, see
[Other environment variables](#other-environment-variables).

`watch` — `smelt watch`, which also takes every `transcode` key:

| Key | Type | Default | CLI flag | Env var |
|---|---|---|---|---|
| `watch.interval` | duration | `5m` | `--interval` | `SMELT_WATCH_INTERVAL` |
| `watch.once` | bool | `false` | `--once` | `SMELT_WATCH_ONCE` |
| `watch.name` | string | `watch` | `--name` | `SMELT_WATCH_NAME` |

`history` — `smelt history`:

| Key | Type | Default | CLI flag | Env var |
|---|---|---|---|---|
| `history.limit` | int | `20` | `--limit` | `SMELT_HISTORY_LIMIT` |
| `history.failed` | bool | `false` | `--failed` | `SMELT_HISTORY_FAILED` |

`clean` — `smelt clean`, which reads `transcode.src` and `transcode.ext` for
`--src` and `--ext`:

| Key | Type | Default | CLI flag | Env var |
|---|---|---|---|---|
| `clean.dry_run` | bool | `false` | `--dry-run` | `SMELT_CLEAN_DRY_RUN` |

`workflow` — `smelt workflow`, which also takes every `transcode` key:

| Key | Type | Default | CLI flag | Env var |
|---|---|---|---|---|
| `workflow.out` | string | `""` (stdout) | `-o`, `--out` | `SMELT_WORKFLOW_OUT` |
| `workflow.name` | string | `""` | `--name` | `SMELT_WORKFLOW_NAME` |
| `workflow.schedule` | string | `""` | `--schedule` | `SMELT_WORKFLOW_SCHEDULE` |
| `workflow.rules` | []string | `[]` | `--rule` (repeatable) | none |

`workflow.rules` has no env var: rules contain spaces, which an env var list
would split on.

`each` and `next` — the script primitives. Generated scripts pass these
explicitly, so a value here only matters when you call them yourself. `each`
reads `transcode.src` and `transcode.ext` for `--src` and `--ext`.

| Key | Type | Default | CLI flag | Env var |
|---|---|---|---|---|
| `each.name` | string | `""` | `--name` | `SMELT_EACH_NAME` |
| `next.worker` | string | `1` | `--worker` | `SMELT_NEXT_WORKER` |
| `next.limit` | int | `0` | `--limit` | `SMELT_NEXT_LIMIT` |

Two kinds of flag are deliberately not settings: `smelt match`'s condition
flags are the test itself, and `smelt config init --force` decides whether to
overwrite the config file, so it can't come from that file.

---

### `profiles` section

Named profiles group codec, CRF, preset, and extra ffmpeg arguments under a
single key. Apply a profile with `--profile <name>` or set it in config.

When `--profile` is specified, it registers the profile's `codec`/`crf`/`preset`
as **built-in defaults**, not overrides — so the actual precedence is
`explicit CLI flag > explicit transcode.codec/crf/preset (config.yaml) >
profile > built-in default`. A profile only fills in values you haven't set
elsewhere; it never overrides an explicit `transcode.*` key already present in
config.yaml. `extra_args` are appended to the ffmpeg argument list after all
computed flags (see [`transcode.ffmpeg_args`](#transcodeffmpeg_args), which
combines with it the same way).

```yaml
profiles:
  web:
    codec: h264
    crf: 28
    preset: fast
    extra_args: ["-movflags", "+faststart"]

  archive:
    codec: h265
    crf: 18
    preset: slow

  mobile:
    codec: h264
    crf: 30
    preset: fast
    max_height: 720
    extra_args: ["-movflags", "+faststart"]
```

#### Profile fields

| Field | Type | Description |
|---|---|---|
| `codec` | string | Same values as `transcode.codec` |
| `crf` | int | Same range as `transcode.crf` |
| `preset` | string | Same values as `transcode.preset` |
| `max_height` | int | Same values as `transcode.max_height` |
| `extra_args` | []string | Raw ffmpeg arguments appended after computed flags |

---

## Other environment variables

| Variable | Effect |
|---|---|
| `SMELT_API_TOKEN` | API token `smelt serve` requires on every request. A secret, so not a config key; `serve.token_file` reads it from a file instead. |
| `SMELT_NOTIFY_URL` | Where `smelt serve` sends run reports (ntfy, Discord or any URL taking JSON). A secret, so not a config key. |
| `SMELT_VAAPI_DEVICE` | Linux only. DRM render node used for VAAPI encode, decode and probing (default `/dev/dri/renderD128`). Not a config key; set it in the environment. |

---

## Precedence

Settings are resolved in this order (highest wins):

```
CLI flag  >  environment variable  >  config.yaml  >  built-in default
```

---

## Minimal config.yaml

```yaml
smelt:
  workers: 8

transcode:
  src: /mnt/media
  codec: h265
  crf: 20
  preset: slow
  inplace: false
```

---

## Full Annotated Example

See [config.yaml.example](../cmd/config.yaml.example), or
generate it locally with:

```bash
smelt config init
```
