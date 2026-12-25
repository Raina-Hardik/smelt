import { Link } from "react-router"
import type { Run } from "@/api/client"
import { usePrograms, useRun, useRuns, useStats } from "@/api/queries"
import { Empty, LoadError, Loading } from "@/components/feedback"
import { elapsed, RunTable, runSummary } from "@/components/run-table"
import { StartButton } from "@/components/start-button"
import { TemperBar } from "@/components/temper-bar"
import { Button } from "@/components/ui/button"
import { bytes, count, relative, splitPath, when } from "@/lib/format"
import { overallProgress } from "@/lib/progress"

export function Dashboard() {
  const runs = useRuns({ limit: 30 })
  const active = useRuns({ limit: 50, status: "running" })
  const programs = usePrograms()
  const recent = (runs.data ?? []).filter((r) => r.status !== "running").slice(0, 10)

  return (
    <div className="space-y-12">
      <header>
        <h1 className="sr-only">Dashboard</h1>
        <Savings />
      </header>

      <section aria-labelledby="now" className="space-y-4">
        <h2 id="now">Running now</h2>
        {active.error ? (
          <LoadError error={active.error} retry={() => void active.refetch()} />
        ) : !active.data ? (
          <Loading />
        ) : active.data.length === 0 ? (
          <p className="text-muted-foreground">Nothing is running.</p>
        ) : (
          <div className="space-y-4">
            {active.data.map((r) => (
              <ActiveRun key={r.run_id} run={r} />
            ))}
          </div>
        )}
      </section>

      <div className="grid gap-12 lg:grid-cols-[minmax(0,1fr)_20rem]">
        <section aria-labelledby="recent" className="space-y-3">
          <h2 id="recent">Recent runs</h2>
          {runs.data && (recent.length ? <RunTable runs={recent} /> : <p className="text-muted-foreground">Finished runs will be listed here.</p>)}
        </section>
        <section aria-labelledby="programs" className="space-y-3">
          <h2 id="programs">Programs</h2>
          {programs.data?.length === 0 && (
            <Empty
              action={
                <Button asChild>
                  <Link to="/programs/new">Create a program</Link>
                </Button>
              }
            >
              A program picks files from a folder and decides what to do with each one.
            </Empty>
          )}
          <ul>
            {programs.data?.map((p) => (
              <li key={p.id} className="flex items-center justify-between gap-3 border-b py-2.5 last:border-0">
                <div className="min-w-0">
                  <Link to={`/programs/${p.id}`} className="block truncate font-medium hover:underline">
                    {p.name || "Unnamed program"}
                  </Link>
                  <p className="text-sm text-muted-foreground">
                    {p.next_run ? <time dateTime={p.next_run} title={when(p.next_run)}>{`Next run ${relative(p.next_run)}`}</time> : "Runs when you start it"}
                  </p>
                </div>
                <StartButton program={p} />
              </li>
            ))}
          </ul>
        </section>
      </div>
    </div>
  )
}

function Savings() {
  const { data } = useStats()
  if (!data) return <p className="min-h-8 text-2xl font-semibold" />
  if (!data.transcoded) return <p className="text-2xl font-semibold text-balance">No files transcoded yet.</p>
  const saved = data.space_saved_bytes
  return (
    <p className="max-w-3xl text-2xl leading-snug font-semibold text-balance">
      {saved >= 0 ? `${bytes(saved)} saved` : `${bytes(-saved)} more space used`} across {count(data.transcoded, "transcoded file")}.
      {data.failed > 0 && ` ${count(data.failed, "file")} failed.`}
    </p>
  )
}

function ActiveRun({ run }: { run: Run }) {
  const { data } = useRun(run.run_id)
  const jobs = data?.jobs ?? []
  const working = jobs.filter((j) => j.status === "running")
  const progress = data && overallProgress(data)
  const name = run.name || "Unnamed run"
  return (
    <article className="rounded-lg border bg-card p-5">
      <div className="flex flex-wrap items-baseline justify-between gap-x-4">
        <h3 className="text-lg font-semibold">
          <Link to={`/runs/${run.run_id}`} className="hover:underline">
            {name}
          </Link>
        </h3>
        <p className="text-sm text-muted-foreground">
          {runSummary(data ?? run)}, {elapsed(run)} so far
        </p>
      </div>
      {progress != null && (
        <div className="mt-3 flex items-center gap-3">
          <TemperBar value={progress} label={`${name}, overall progress`} />
          <span className="w-11 text-right font-medium">{Math.floor(progress)}%</span>
        </div>
      )}
      <ul className="mt-4 space-y-2 text-sm">
        {working.map((j) => (
          <li key={j.id} className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-4 gap-y-1 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_7rem]">
            <span className="truncate" title={j.source_path}>
              {splitPath(j.source_path)[1]}
            </span>
            <span className="max-sm:order-last max-sm:col-span-2">
              <TemperBar thin value={j.pct * 100} label={splitPath(j.source_path)[1]} />
            </span>
            <span className="text-right text-muted-foreground">
              {Math.floor(j.pct * 100)}%{j.speed && ` at ${j.speed}`}
            </span>
          </li>
        ))}
        {data && working.length === 0 && <li className="text-muted-foreground">Looking for files to work on.</li>}
      </ul>
    </article>
  )
}
