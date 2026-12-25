import type { Job, RunDetail } from "@/api/client"

/** Percent of a run's files handled, counting part-done files; null until its size is known. */
export function overallProgress(run: RunDetail): number | null {
  if (run.total <= 0) return null
  const finished = run.jobs.filter((j) => j.status !== "running" && j.status !== "queued").length
  const partial = run.jobs.reduce((sum, j) => sum + (j.status === "running" ? j.pct : 0), 0)
  const handled = Math.max(finished, run.ok + run.failed + run.skipped)
  return Math.min(100, ((handled + partial) / run.total) * 100)
}

const ORDER = ["running", "failed", "queued", "done", "skipped"]

/** What needs attention first: running, then failures, then the rest, newest first. */
export function sortJobs(jobs: Job[]): Job[] {
  return jobs.toSorted((a, b) => ORDER.indexOf(a.status) - ORDER.indexOf(b.status) || Date.parse(b.updated_at) - Date.parse(a.updated_at) || a.id - b.id)
}
