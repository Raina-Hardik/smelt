import { expect, test } from "vitest"
import { buildArgs, describeAction, describeCond, parseArgs, replacesOriginals, splitFlags } from "./rules"

test("known flags become fields and unknown ones survive untouched", () => {
  const args = ["--codec", "h265", "--crf=20", "--inplace", "--force", "--ffmpeg-arg", "'-vf scale=1280:-2'", "--audio-lang", "eng,jpn", "--max-height=1080", "--only-if-smaller"]
  const o = parseArgs(args)
  expect(o).toMatchObject({ codec: "h265", crf: "20", inplace: true, audioLang: "eng,jpn", maxHeight: "1080", onlyIfSmaller: true, other: "--force --ffmpeg-arg '-vf scale=1280:-2'" })
  expect(buildArgs(o)).toEqual(["--codec", "h265", "--crf", "20", "--audio-lang", "eng,jpn", "--max-height", "1080", "--only-if-smaller", "--inplace", "--force", "--ffmpeg-arg", "'-vf scale=1280:-2'"])
  expect(parseArgs(buildArgs(o))).toEqual(o)
})

test("several flags in one token are split", () => {
  expect(parseArgs(["--codec 'av1'", "--preset 'slow'"])).toMatchObject({ codec: "av1", preset: "slow", other: "" })
})

test("a repeated or valueless flag is kept rather than dropped", () => {
  expect(parseArgs(["--codec", "h264", "--codec", "av1"])).toMatchObject({ codec: "h264", other: "--codec av1" })
  expect(parseArgs(["--crf"]).other).toBe("--crf")
  expect(parseArgs(["--crf", "--force"]).other).toBe("--crf --force")
})

test("splitFlags keeps quoted values whole", () => {
  expect(splitFlags(" --suffix='.a b'  --force ")).toEqual(["--suffix='.a b'", "--force"])
})

test("in-place replacement is detected however it is written", () => {
  const rule = (args: string[]) => [{ when: [], do: { cmd: "transcode" as const, args } }]
  expect(replacesOriginals(rule(["--inplace"]))).toBe(true)
  expect(replacesOriginals(rule(["--codec h265 --inplace=1"]))).toBe(true)
  expect(replacesOriginals(rule(["--codec", "h265"]))).toBe(false)
})

test("rules read as sentences", () => {
  expect(describeCond({ field: "height", op: "gt", value: "1080" })).toBe("height is over 1080 pixels")
  expect(describeCond({ field: "audio-lang", op: "ne", value: "eng" })).toBe("audio language does not include eng")
  expect(describeAction({ do: { cmd: "transcode", args: ["--codec", "av1", "--inplace"] } })).toBe("transcode to AV1, replacing the original")
  expect(describeAction({ do: { cmd: "transcode", args: ["--codec", "copy", "--audio-lang", "eng"] } })).toBe("change tracks only, leaving the video as it is")
})
