import { Link } from "react-router"
import type { Run, RunDetail } from "@/api/client"
import { Status } from "@/components/status"
import { count, duration, relative, when } from "@/lib/format"

/** Counts by outcome. A live run's totals only land when it ends, so its files are counted instead. */
export function runSummary(r: Run | RunDetail): string {
  if (r.status === "running") {
    if (!("jobs" in r) || !r.total) return "Starting"
    const finished = r.jobs.filter((j) => j.status !== "running" && j.status !== "queued").length
    const failed = r.jobs.filter((j) => j.status === "failed").length
    return `${finished.toLocaleString()} of ${count(r.total, "file")} handled${failed ? `, ${failed.toLocaleString()} failed` : ""}`
  }
  const parts = [r.ok && `${r.ok.toLocaleString()} done`, r.failed && `${r.failed.toLocaleString()} failed`, r.skipped && `${r.skipped.toLocaleString()} skipped`].filter(Boolean)
  return parts.join(", ") || "No files"
}

export const elapsed = (r: Run) => duration((r.finished_at ? Date.parse(r.finished_at) : Date.now()) - Date.parse(r.started_at))

export function RunTable({ runs }: { runs: Run[] }) {
  return (
    <table className="w-full text-left text-sm">
      <thead className="text-muted-foreground max-sm:sr-only">
        <tr className="border-b">
          <th className="py-2 pr-4 font-medium">Program</th>
          <th className="py-2 pr-4 font-medium">Status</th>
          <th className="py-2 pr-4 font-medium">Files</th>
          <th className="py-2 pr-4 font-medium">Took</th>
          <th className="py-2 font-medium">Started</th>
        </tr>
      </thead>
      <tbody>
        {runs.map((r) => (
          <tr key={r.run_id} className="relative border-b last:border-0 hover:bg-accent/50 max-sm:grid max-sm:grid-cols-[1fr_auto] max-sm:gap-x-4 max-sm:py-2">
            <td className="py-2.5 pr-4 max-sm:py-0.5">
              <Link to={`/runs/${r.run_id}`} className="font-medium before:absolute before:inset-0 hover:underline">
                {r.name || "Unnamed run"}
              </Link>
              {r.message && <p className="max-w-prose text-muted-foreground">{r.message}</p>}
            </td>
            <td className="py-2.5 pr-4 max-sm:py-0.5 max-sm:pr-0 max-sm:text-right">
              <Status value={r.status} />
            </td>
            <td className="py-2.5 pr-4 max-sm:py-0.5">{r.status === "running" ? (r.total ? count(r.total, "file") : "") : runSummary(r)}</td>
            <td className="py-2.5 pr-4 whitespace-nowrap max-sm:hidden">{elapsed(r)}</td>
            <td className="py-2.5 whitespace-nowrap max-sm:py-0.5 max-sm:text-right">
              <time dateTime={r.started_at} title={when(r.started_at)}>
                {relative(r.started_at)}
              </time>
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}
