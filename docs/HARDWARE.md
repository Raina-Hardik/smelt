# Running politely on constrained hardware

## Keep it cool with `--max-temp`

```bash
smelt transcode --src /mnt/media --max-temp auto
```

This is the setting to try first on a laptop or a small server (Linux only). It
works with every encoder, hardware or software:

- Encoding starts at 40% load and speeds up while the chip stays below the limit.
- At the limit it slows down, and keeps adjusting for as long as it runs.
- Within 5 °C of the hardware's critical temperature it pauses until the chip has
  cooled.

`auto` stays 20 °C below the critical temperature the hardware reports, and never
goes above 75 °C. Give a number from 50 to 95 to choose the limit yourself.
Encoding takes longer when the limit is low, but quality is not affected. After
each file, the log shows the average and hottest temperature and the average load.

The limit applies to the typical temperature over about 10 seconds. Modern
processors can jump 20 °C for a moment whenever any program wakes up, even with no
encode running, so the hottest reading can be well above the limit.

smelt slows ffmpeg down by pausing it for part of every second. It reads the
sensors for the processor, for AMD and Intel graphics, and for NVIDIA graphics
through `nvidia-smi`. If it can't read any, it reports an error instead of
running without a limit, and it stops the file if it loses them for about 10
seconds. Heat from other programs counts too, so smelt can slow
down because something else is busy, but never below 10% load unless the chip is
close to critical.

## The other settings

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

`--max-temp` watches temperature only, and on anything but Linux it is an error. Everything past `--max-temp`, `--hwdecode`, `--decode-threads`,
`--workers` and `--chunk-duration` is OS-level throttling, and which tool that means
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
