import type { components } from "@/api/schema"

export type Rule = components["schemas"]["Rule"]
export type Cond = components["schemas"]["Cond"]
export type Field = Cond["field"]
export type Op = Cond["op"]

interface FieldInfo {
  label: string
  ops: Op[]
  initial: string
  hint?: string
  options?: [value: string, label: string][]
}

// Mirrors validFieldOps in internal/workflow/program.go; the server has the
// final say and its message is shown next to the preview.
export const FIELDS: Record<Field, FieldInfo> = {
  codec: {
    label: "Video codec",
    ops: ["ne", "eq"],
    initial: "hevc",
    options: [["hevc", "H.265"], ["h264", "H.264"], ["av1", "AV1"], ["vp9", "VP9"], ["mpeg4", "MPEG-4"], ["mpeg2video", "MPEG-2"], ["vc1", "VC-1"]],
  },
  height: { label: "Height", ops: ["gt", "lt", "ge", "le"], initial: "1080", hint: "pixels" },
  width: { label: "Width", ops: ["gt", "lt"], initial: "1920", hint: "pixels" },
  size: { label: "File size", ops: ["gt", "lt"], initial: "5GB", hint: "such as 700MB or 5GB" },
  bitrate: { label: "Bitrate", ops: ["gt", "lt"], initial: "8000", hint: "kbps" },
  duration: { label: "Length", ops: ["gt", "lt"], initial: "600", hint: "seconds" },
  hdr: {
    label: "Dynamic range",
    ops: ["eq", "ne"],
    initial: "sdr",
    options: [["sdr", "SDR"], ["hdr10", "HDR10"], ["hlg", "HLG"], ["dv", "Dolby Vision"]],
  },
  depth: { label: "Bit depth", ops: ["eq", "gt", "lt"], initial: "10", hint: "bits" },
  audio: { label: "First audio codec", ops: ["eq", "ne"], initial: "aac", hint: "such as aac, ac3 or dts" },
  "audio-lang": { label: "Audio language", ops: ["eq", "ne"], initial: "eng", hint: "such as eng or jpn" },
  "sub-lang": { label: "Subtitle language", ops: ["eq", "ne"], initial: "eng", hint: "such as eng or jpn" },
  ext: { label: "Extension", ops: ["eq", "ne"], initial: "mkv", hint: "without the dot" },
}

const OP_LABELS: Record<Op, string> = { eq: "is", ne: "is not", gt: "is over", lt: "is under", ge: "is at least", le: "is at most" }

export function opLabel(field: Field, op: Op): string {
  if (field.endsWith("-lang")) return op === "eq" ? "includes" : "does not include"
  return OP_LABELS[op]
}

export function describeCond(c: Cond): string {
  const info = FIELDS[c.field]
  const value = info.options?.find(([v]) => v === c.value)?.[1] ?? c.value
  const unit = ["pixels", "kbps", "seconds", "bits"].includes(info.hint ?? "") ? ` ${info.hint}` : ""
  return `${info.label.toLowerCase()} ${opLabel(c.field, c.op)} ${value}${unit}`
}

export interface TranscodeOptions {
  profile: string
  codec: string
  crf: string
  preset: string
  audioLang: string
  subLang: string
  maxHeight: string
  onlyIfSmaller: boolean
  inplace: boolean
  other: string
}

const VALUE_FLAGS = {
  "--profile": "profile",
  "--codec": "codec",
  "--crf": "crf",
  "--preset": "preset",
  "--audio-lang": "audioLang",
  "--sub-lang": "subLang",
  "--max-height": "maxHeight",
} as const

const unquote = (s: string) => (/^'[^']*'$/.test(s) ? s.slice(1, -1) : s)
const quote = (s: string) => (/^[A-Za-z0-9_./:=,@%+-]+$/.test(s) ? s : `'${s.replaceAll("'", "")}'`)

/** Splits typed flags on spaces, keeping single-quoted values whole. */
export function splitFlags(text: string): string[] {
  return text.match(/(?:'[^']*'|[^\s'])+/g) ?? []
}

/** Reads the flags the form has controls for; the rest stay verbatim in `other`. */
export function parseArgs(args: string[] = []): TranscodeOptions {
  const o: TranscodeOptions = { profile: "", codec: "", crf: "", preset: "", audioLang: "", subLang: "", maxHeight: "", onlyIfSmaller: false, inplace: false, other: "" }
  // The CLI also accepts several flags in one token ("--codec 'h265'").
  const tokens = args.flatMap(splitFlags)
  const other: string[] = []
  for (let i = 0; i < tokens.length; i++) {
    const token = tokens[i]
    const eq = token.indexOf("=")
    const name = eq > 0 ? token.slice(0, eq) : token
    const key = VALUE_FLAGS[name as keyof typeof VALUE_FLAGS]
    const value = eq > 0 ? token.slice(eq + 1) : tokens[i + 1]
    if (token === "--inplace" || token === "--inplace=true") {
      o.inplace = true
    } else if (token === "--only-if-smaller" || token === "--only-if-smaller=true") {
      o.onlyIfSmaller = true
    } else if (key && !o[key] && value && (eq > 0 || !value.startsWith("--"))) {
      o[key] = unquote(value)
      if (eq <= 0) i++
    } else {
      other.push(token)
    }
  }
  o.other = other.join(" ")
  return o
}

export function buildArgs(o: TranscodeOptions): string[] {
  const args: string[] = []
  for (const [flag, key] of Object.entries(VALUE_FLAGS)) {
    const value = o[key].trim()
    if (value) args.push(flag, quote(value))
  }
  if (o.onlyIfSmaller) args.push("--only-if-smaller")
  if (o.inplace) args.push("--inplace")
  return [...args, ...splitFlags(o.other)]
}

/** True when running these rules can replace original files. */
export function replacesOriginals(rules: Rule[]): boolean {
  return rules.some((r) => r.do.cmd === "transcode" && (r.do.args ?? []).flatMap(splitFlags).some((a) => a === "--inplace" || /^--inplace=(true|t|1)$/i.test(a)))
}

export function describeAction(r: Rule): string {
  if (r.do.cmd === "skip") return "skip"
  if (r.do.cmd === "check") return "check for damage"
  const o = parseArgs(r.do.args ?? [])
  if (o.codec === "copy") return `change tracks only, leaving the video as it is${o.inplace ? ", replacing the original" : ""}`
  const target = o.profile ? `with the ${o.profile} profile` : `to ${({ h265: "H.265", h264: "H.264", av1: "AV1", vp9: "VP9" } as Record<string, string>)[o.codec] ?? (o.codec || "H.265")}`
  return `transcode ${target}${o.inplace ? ", replacing the original" : ""}`
}
