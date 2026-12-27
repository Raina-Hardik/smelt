#!/usr/bin/env bash
# Regenerate the tiny dynamic HDR fixtures in internal/ffmpeg/testdata/.
#
# dv-p81.mkv          Dolby Vision profile 8.1: RPUs in the stream and a
#                     configuration record, as a properly muxed release has.
# dv-rpu-only.mkv     the same RPUs with no configuration record, as some older
#                     muxers leave them; only the frames show it is Dolby Vision.
# hdr10plus.mkv       HDR10 with HDR10+ dynamic metadata on every frame.
# dv-hdr10plus.mkv    both: Dolby Vision profile 8.1 RPUs and HDR10+.
#
# Needs ffmpeg 7 or newer (for the dovi_rpu filter, with libx265) and dovi_tool
# (https://github.com/quietvoid/dovi_tool) on $PATH.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
OUT="$SCRIPT_DIR/../internal/ffmpeg/testdata"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

FRAMES=24
HDR10="hdr10=1:repeat-headers=1:colorprim=bt2020:transfer=smpte2084:colormatrix=bt2020nc"
HDR10+=":master-display=G(13250,34500)B(7500,3000)R(34000,16000)WP(15635,16450)L(10000000,1):max-cll=1000,400"

# HDR10+ metadata in the JSON layout x265 and hdr10plus_tool share.
{
  printf '{"JSONInfo":{"HDR10plusProfile":"B","Version":"1.0"},"SceneInfo":['
  for ((i = 0; i < FRAMES; i++)); do
    ((i > 0)) && printf ','
    printf '{"BezierCurveData":{"Anchors":[256,512,768,1023,1023,1023,1023,1023,1023],"KneePointX":150,"KneePointY":1500},'
    printf '"LuminanceParameters":{"AverageRGB":1000,"LuminanceDistributions":{"DistributionIndex":[1,5,10,25,50,75,90,95,99],'
    printf '"DistributionValues":[100,200,300,500,800,1200,2000,3000,5000]},"MaxScl":[10000,10000,10000]},'
    printf '"NumberOfWindows":1,"TargetedSystemDisplayMaximumLuminance":400,"SceneFrameIndex":%d,"SceneId":0,"SequenceFrameIndex":%d}' "$i" "$i"
  done
  printf '],"SceneInfoSummary":{"SceneFirstFrameIndex":[0],"SceneFrameNumbers":[%d]},"ToolInfo":{"Tool":"smelt","Version":"1"}}\n' "$FRAMES"
} >"$WORK/hdr10plus.json"

# HDR10 base layers without B-frames, so the raw streams can be muxed again.
base() {
  ffmpeg -hide_banner -loglevel error -y -f lavfi -i "testsrc2=s=320x180:r=24:d=1" \
    -c:v libx265 -pix_fmt yuv420p10le -x265-params "log-level=error:bframes=0:$HDR10$1" \
    -f hevc "$2"
}
base "" "$WORK/base.hevc"
base ":dhdr10-info=$WORK/hdr10plus.json" "$WORK/plus.hevc"

cat >"$WORK/rpu.json" <<EOF
{"cm_version": "V40", "length": $FRAMES, "profile": "8.1",
 "level6": {"max_display_mastering_luminance": 1000, "min_display_mastering_luminance": 1,
            "max_content_light_level": 1000, "max_frame_average_light_level": 400}}
EOF
dovi_tool generate -j "$WORK/rpu.json" -o "$WORK/rpu.bin" >/dev/null
dovi_tool inject-rpu -i "$WORK/base.hevc" --rpu-in "$WORK/rpu.bin" -o "$WORK/dv.hevc" >/dev/null
dovi_tool inject-rpu -i "$WORK/plus.hevc" --rpu-in "$WORK/rpu.bin" -o "$WORK/dvplus.hevc" >/dev/null

mux() {
  ffmpeg -hide_banner -loglevel error -y -fflags +genpts -r 24 -i "$1" \
    -f lavfi -i "sine=f=440:d=1" -map 0 -map 1 -c:v copy -c:a aac -b:a 32k "$2"
}
mkdir -p "$OUT"
mux "$WORK/dv.hevc" "$OUT/dv-rpu-only.mkv"
mux "$WORK/plus.hevc" "$OUT/hdr10plus.mkv"
mux "$WORK/dvplus.hevc" "$WORK/dvplus.mkv"
# The dovi_rpu filter writes the configuration record from the RPUs it reads.
for pair in "$OUT/dv-rpu-only.mkv:$OUT/dv-p81.mkv" "$WORK/dvplus.mkv:$OUT/dv-hdr10plus.mkv"; do
  ffmpeg -hide_banner -loglevel error -y -i "${pair%%:*}" -map 0 -c copy \
    -bsf:v dovi_rpu=compression=none "${pair##*:}"
done

ls -l "$OUT"/*.mkv
