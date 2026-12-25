export interface LogLine {
  time?: string
  level?: string
  message: string
  details?: string
}

/** Reads one line of a run's output: smelt's JSON log lines, or plain text from anything else. */
export function parseLogLine(line: string): LogLine {
  if (!line.startsWith("{")) return { message: line }
  let o: Record<string, unknown>
  try {
    o = JSON.parse(line)
  } catch {
    return { message: line }
  }
  const { time, level, message, file, run_id: _, ...rest } = o
  const details = [file, ...Object.entries(rest).map(([k, v]) => `${k}: ${typeof v === "string" ? v : JSON.stringify(v)}`)].filter(Boolean)
  const at = typeof time === "string" ? new Date(time) : undefined
  return {
    time: at && !Number.isNaN(at.getTime()) ? at.toLocaleTimeString(undefined, { hour12: false }) : undefined,
    level: typeof level === "string" ? level : undefined,
    message: typeof message === "string" ? message : line,
    details: details.join(", ") || undefined,
  }
}
