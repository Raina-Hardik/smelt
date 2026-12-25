import { useLayoutEffect, useMemo, useRef, useState } from "react"
import { Link, useParams } from "react-router"
import { toast } from "sonner"
import { ApiError, type Job } from "@/api/client"
import { useCancelRun, useRun, useRunLog } from "@/api/queries"
import { Confirm } from "@/components/confirm"
import { Empty, LoadError, Loading } from "@/components/feedback"
import { elapsed, runSummary } from "@/components/run-table"
import { Status } from "@/components/status"
import { TemperBar } from "@/components/temper-bar"
import { Button } from "@/components/ui/button"
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select"
import { splitPath, when } from "@/lib/format"
import { parseLogLine } from "@/lib/log"
import { overallProgress, sortJobs } from "@/lib/progress"

export function RunDetailPage() {
  const id = useParams().id!
  const run = useRun(id)
  const cancel = useCancelRun()
  const [asking, setAsking] = useState(false)

  if (run.error instanceof ApiError && run.error.status === 404) {
    return (
      <Empty
        action={
          <Button asChild variant="outline">
            <Link to="/history">Open history</Link>
          </Button>
        }
      >
        This run isn't in the history database.
      </Empty>
    )
  }
  if (!run.data) return run.error ? <LoadError error={run.error} retry={() => void run.refetch()} /> : <Loading />

  const r = run.data
  const progress = overallProgress(r)
  return (
    <div className="space-y-10">
      <header className="space-y-4">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="space-y-1">
            <h1>{r.name || "Unnamed run"}</h1>
            <p className="flex flex-wrap items-center gap-x-4 gap-y-1 text-muted-foreground">
              <Status value={r.status} />
              <span>{runSummary(r)}</span>
              <span>
                Started {when(r.started_at)}, {r.finished_at ? `took ${elapsed(r)}` : `${elapsed(r)} so far`}
              </span>
            </p>
          </div>
          <div className="flex gap-2">
            {r.program_id && (
              <Button asChild variant="outline">
                <Link to={`/programs/${r.program_id}`}>Open program</Link>
              </Button>
            )}
            {r.status === "running" && (
              <Button variant="destructive" disabled={cancel.isPending} onClick={() => setAsking(true)}>
                Cancel run
              </Button>
            )}
          </div>
        </div>
        {r.message && <p className="max-w-prose border-l-2 border-input pl-3">{r.message}</p>}
        {r.status === "running" && progress != null && (
          <div className="flex items-center gap-3">
            <TemperBar value={progress} label="Overall progress" />
            <span className="w-11 text-right font-medium">{Math.floor(progress)}%</span>
          </div>
        )}
      </header>

      <Jobs jobs={r.jobs} running={r.status === "running"} />
      <Log id={id} />

      <Confirm
        open={asking}
        onOpenChange={setAsking}
        title="Cancel this run?"
        action="Cancel run"
        dismiss="Keep running"
        destructive
        onConfirm={() =>
          cancel.mutate(id, {
            onSuccess: () => toast.success("Run cancelled"),
            onError: (e) => toast.error("The run was not cancelled", { description: e.message }),
          })
        }
      >
        Files in progress are abandoned and their partial output is deleted. Finished files stay as they are.
      </Confirm>
    </div>
  )
}

const PAGE = 100

function Jobs({ jobs, running }: { jobs: Job[]; running: boolean }) {
  const [status, setStatus] = useState("")
  const [shown, setShown] = useState(PAGE)
  const sorted = useMemo(() => sortJobs(status ? jobs.filter((j) => j.status === status) : jobs), [jobs, status])
  const statuses = useMemo(() => [...new Set(jobs.map((j) => j.status))], [jobs])

  return (
    <section aria-labelledby="files" className="space-y-3">
      <div className="flex items-center justify-between gap-4">
        <h2 id="files">Files</h2>
        {statuses.length > 1 && (
          <NativeSelect size="sm" aria-label="Show files" value={status} onChange={(e) => setStatus(e.target.value)}>
            <NativeSelectOption value="">All files</NativeSelectOption>
            {["running", "failed", "done", "skipped"].filter((s) => statuses.includes(s)).map((s) => (
              <NativeSelectOption key={s} value={s}>
                {s[0].toUpperCase() + s.slice(1)}
              </NativeSelectOption>
            ))}
          </NativeSelect>
        )}
      </div>
      {jobs.length === 0 && <p className="text-muted-foreground">{running ? "Looking for files to work on." : "No file matched a rule in this run."}</p>}
      <ul>
        {sorted.slice(0, shown).map((j) => {
          const [dir, name] = splitPath(j.source_path)
          return (
            <li key={j.id} className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-6 gap-y-1 border-b py-2.5 text-sm last:border-0 sm:grid-cols-[minmax(0,1fr)_12rem_7rem]">
              <div className="min-w-0">
                <p className="font-medium [overflow-wrap:anywhere]">{name}</p>
                <p className="truncate text-muted-foreground" title={dir}>
                  {dir}
                </p>
                {j.message && <p className={`max-w-prose [overflow-wrap:anywhere] ${j.status === "failed" ? "text-destructive" : "text-muted-foreground"}`}>{j.message}</p>}
              </div>
              <div className="max-sm:order-last max-sm:col-span-2">
                {j.status === "running" && (
                  <div className="space-y-1">
                    <TemperBar thin value={j.pct * 100} label={name} />
                    <p className="text-muted-foreground">
                      {Math.floor(j.pct * 100)}%{j.speed && ` at ${j.speed}`}
                    </p>
                  </div>
                )}
              </div>
              <Status value={j.status} />
            </li>
          )
        })}
      </ul>
      {sorted.length > shown && (
        <Button variant="outline" onClick={() => setShown((n) => n + PAGE * 5)}>
          Show more ({(sorted.length - shown).toLocaleString()} left)
        </Button>
      )}
    </section>
  )
}

function Log({ id }: { id: string }) {
  const log = useRunLog(id)
  const lines = useMemo(() => log.text.split("\n").filter(Boolean).map(parseLogLine), [log.text])
  const box = useRef<HTMLPreElement>(null)
  const follow = useRef(true)
  useLayoutEffect(() => {
    if (follow.current && box.current) box.current.scrollTop = box.current.scrollHeight
  }, [log.text])

  return (
    <section aria-labelledby="log" className="space-y-3">
      <h2 id="log">Log</h2>
      {log.missing ? (
        <p className="text-muted-foreground">This run has no saved log.</p>
      ) : !log.text ? (
        <p className="text-muted-foreground">{log.complete ? "The log is empty." : "Waiting for output."}</p>
      ) : (
        <>
          {log.trimmed && <p className="text-sm text-muted-foreground">Showing the end of a long log.</p>}
          <pre
            ref={box}
            // Focusable so it can be scrolled from the keyboard.
            tabIndex={0}
            onScroll={(e) => {
              const el = e.currentTarget
              follow.current = el.scrollHeight - el.scrollTop - el.clientHeight < 40
            }}
            className="max-h-96 overflow-auto rounded-md border bg-card p-4 font-mono text-xs leading-relaxed break-words whitespace-pre-wrap"
          >
            {lines.map((l, i) => (
              <div key={i} className={l.level === "error" || l.level === "fatal" ? "text-destructive" : undefined}>
                {l.time && <span className="text-muted-foreground">{l.time} </span>}
                {l.message}
                {l.details && <span className="text-muted-foreground"> {l.details}</span>}
              </div>
            ))}
          </pre>
        </>
      )}
    </section>
  )
}
