export function bytes(n: number): string {
  const units = ["B", "KB", "MB", "GB", "TB", "PB"]
  let i = 0
  let v = Math.abs(n)
  while (v >= 1000 && i < units.length - 1) {
    v /= 1000
    i++
  }
  return `${n < 0 ? "-" : ""}${v >= 100 || i === 0 ? Math.round(v) : v.toFixed(1)} ${units[i]}`
}

export function duration(ms: number): string {
  const s = Math.max(0, Math.round(ms / 1000))
  if (s < 60) return `${s}s`
  const m = Math.floor(s / 60)
  if (m < 60) return `${m}m ${s % 60}s`
  const h = Math.floor(m / 60)
  return h < 24 ? `${h}h ${m % 60}m` : `${Math.floor(h / 24)}d ${h % 24}h`
}

const dateTime = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" })
export const when = (iso: string) => dateTime.format(new Date(iso))

export function relative(iso: string, now = Date.now()): string {
  const s = Math.round((new Date(iso).getTime() - now) / 1000)
  const rtf = new Intl.RelativeTimeFormat("en", { numeric: "auto" })
  const abs = Math.abs(s)
  if (abs < 60) return s <= 0 ? "just now" : "in under a minute"
  if (abs < 3600) return rtf.format(Math.trunc(s / 60), "minute")
  if (abs < 86400) return rtf.format(Math.trunc(s / 3600), "hour")
  return rtf.format(Math.trunc(s / 86400), "day")
}

export const count = (n: number, one: string, many = `${one}s`) => `${n.toLocaleString()} ${n === 1 ? one : many}`

/** Splits a path into its folder and file name, for either separator. */
export function splitPath(p: string): [dir: string, name: string] {
  const i = Math.max(p.lastIndexOf("/"), p.lastIndexOf("\\"))
  return i < 0 ? ["", p] : [p.slice(0, i), p.slice(i + 1)]
}

// oxlint-disable-next-line no-control-regex
const ANSI = new RegExp("\\u001b\\[[0-9;?]*[A-Za-z]", "g")
export const stripAnsi = (s: string) => s.replace(ANSI, "")
