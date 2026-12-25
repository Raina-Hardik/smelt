import { useSearchParams } from "react-router"
import type { RunStatus } from "@/api/client"
import { useRuns } from "@/api/queries"
import { LoadError, Loading } from "@/components/feedback"
import { RunTable } from "@/components/run-table"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select"

const PAGE = 100

export function History() {
  const [params, setParams] = useSearchParams()
  const status = (params.get("status") || undefined) as RunStatus | undefined
  const from = params.get("from") ?? ""
  const to = params.get("to") ?? ""
  const limit = Number(params.get("limit")) || PAGE
  const runs = useRuns({ limit, status })
  const set = (key: string, value: string) =>
    setParams(
      (p) => {
        if (value) p.set(key, value)
        else p.delete(key)
        return p
      },
      { replace: true },
    )

  const start = from ? new Date(`${from}T00:00`).getTime() : -Infinity
  const end = to ? new Date(`${to}T23:59:59.999`).getTime() : Infinity
  const shown = runs.data?.filter((r) => Date.parse(r.started_at) >= start && Date.parse(r.started_at) <= end)
  const more = (runs.data?.length ?? 0) >= limit
  const filtered = !!(status || from || to)

  return (
    <div className="space-y-6">
      <h1>History</h1>
      <form className="flex flex-wrap items-end gap-4" onSubmit={(e) => e.preventDefault()}>
        <div className="space-y-1.5">
          <Label htmlFor="status">Status</Label>
          <NativeSelect id="status" value={status ?? ""} onChange={(e) => set("status", e.target.value)}>
            <NativeSelectOption value="">Any status</NativeSelectOption>
            <NativeSelectOption value="running">Running</NativeSelectOption>
            <NativeSelectOption value="done">Done</NativeSelectOption>
            <NativeSelectOption value="failed">Failed</NativeSelectOption>
            <NativeSelectOption value="cancelled">Cancelled</NativeSelectOption>
          </NativeSelect>
        </div>
        <div className="space-y-1.5">
          <Label htmlFor="from">Started from</Label>
          <Input id="from" type="date" value={from} max={to || undefined} onChange={(e) => set("from", e.target.value)} />
        </div>
        <div className="space-y-1.5">
          <Label htmlFor="to">Until</Label>
          <Input id="to" type="date" value={to} min={from || undefined} onChange={(e) => set("to", e.target.value)} />
        </div>
        {filtered && (
          <Button type="button" variant="ghost" onClick={() => setParams({}, { replace: true })}>
            Clear filters
          </Button>
        )}
      </form>
      {runs.error && !runs.data ? (
        <LoadError error={runs.error} retry={() => void runs.refetch()} />
      ) : !shown ? (
        <Loading />
      ) : shown.length ? (
        <RunTable runs={shown} />
      ) : (
        <p className="text-muted-foreground">{filtered ? `No matching runs${more ? ` among the latest ${limit}` : ""}.` : "No runs yet. Start a program to see it here."}</p>
      )}
      {more && (
        <Button variant="outline" onClick={() => set("limit", String(limit + PAGE * 4))}>
          Load older runs
        </Button>
      )}
    </div>
  )
}
