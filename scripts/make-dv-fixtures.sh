#!/usr/bin/env bash
# Regenerate the tiny Dolby Vision fixtures in internal/ffmpeg/testdata/.
#
# dv-p81.mkv          profile 8.1: RPUs in the stream and a configuration record,
#                     as a properly muxed release has.
# dv-rpu-only.mkv     the same RPUs with no configuration record, as some older
#                     muxers leave them; only the frames show it is Dolby Vision.
#
# Needs ffmpeg 7 or newer (for -dolbyvision and the dovi_rpu filter) and
# dovi_tool (https://github.com/quietvoid/dovi_tool) on $PATH.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
OUT="$SCRIPT_DIR/../internal/ffmpeg/testdata"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

FRAMES=24
HDR10="hdr10=1:repeat-headers=1:colorprim=bt2020:transfer=smpte2084:colormatrix=bt2020nc"
HDR10+=":master-display=G(13250,34500)B(7500,3000)R(34000,16000)WP(15635,16450)L(10000000,1):max-cll=1000,400"

# An HDR10 base layer without B-frames, so the raw stream can be muxed again.
ffmpeg -hide_banner -loglevel error -y -f lavfi -i "testsrc2=s=320x180:r=24:d=1" \
  -c:v libx265 -pix_fmt yuv420p10le -x265-params "log-level=error:bframes=0:$HDR10" \
  -f hevc "$WORK/base.hevc"

cat >"$WORK/rpu.json" <<EOF
{"cm_version": "V40", "length": $FRAMES, "profile": "8.1",
 "level6": {"max_display_mastering_luminance": 1000, "min_display_mastering_luminance": 1,
            "max_content_light_level": 1000, "max_frame_average_light_level": 400}}
EOF
dovi_tool generate -j "$WORK/rpu.json" -o "$WORK/rpu.bin" >/dev/null
dovi_tool inject-rpu -i "$WORK/base.hevc" --rpu-in "$WORK/rpu.bin" -o "$WORK/dv.hevc" >/dev/null

mkdir -p "$OUT"
ffmpeg -hide_banner -loglevel error -y -fflags +genpts -r 24 -i "$WORK/dv.hevc" \
  -f lavfi -i "sine=f=440:d=1" -map 0 -map 1 -c:v copy -c:a aac -b:a 32k -shortest \
  "$OUT/dv-rpu-only.mkv"
# The dovi_rpu filter writes the configuration record from the RPUs it reads.
ffmpeg -hide_banner -loglevel error -y -i "$OUT/dv-rpu-only.mkv" -map 0 -c copy \
  -bsf:v dovi_rpu=compression=none "$OUT/dv-p81.mkv"

ls -l "$OUT"/dv-*.mkv
