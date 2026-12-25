import { Trash2 } from "lucide-react"
import { useState } from "react"
import { Link } from "react-router"
import { toast } from "sonner"
import type { Program } from "@/api/client"
import { useDeleteProgram, usePrograms } from "@/api/queries"
import { Confirm } from "@/components/confirm"
import { Empty, LoadError, Loading } from "@/components/feedback"
import { StartButton } from "@/components/start-button"
import { Button } from "@/components/ui/button"
import { relative, when } from "@/lib/format"
import { describeAction, describeCond } from "@/lib/rules"
import { describeSchedule } from "@/lib/schedule"

export function Programs() {
  const programs = usePrograms()
  const [deleting, setDeleting] = useState<Program | null>(null)
  const del = useDeleteProgram()

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <h1>Programs</h1>
        <Button asChild>
          <Link to="/programs/new">New program</Link>
        </Button>
      </div>

      {programs.error && !programs.data ? (
        <LoadError error={programs.error} retry={() => void programs.refetch()} />
      ) : !programs.data ? (
        <Loading />
      ) : programs.data.length === 0 ? (
        <Empty>
          A program picks files from a folder and decides what to do with each one. For example: transcode everything that isn't H.265, and leave the rest alone.
        </Empty>
      ) : (
        <ul className="space-y-4">
          {programs.data.map((p) => (
            <li key={p.id} className="rounded-lg border bg-card p-5">
              <div className="flex flex-wrap items-start justify-between gap-4">
                <div className="min-w-0 space-y-0.5">
                  <h2>
                    <Link to={`/programs/${p.id}`} className="hover:underline">
                      {p.name || "Unnamed program"}
                    </Link>
                  </h2>
                  <p className="text-sm text-muted-foreground [overflow-wrap:anywhere]">
                    {p.src}, {p.ext.join(", ")} files
                  </p>
                  <p className="text-sm text-muted-foreground">
                    {p.schedule ? describeSchedule(p.schedule) : "Runs when you start it"}
                    {p.next_run && (
                      <>
                        , next <time dateTime={p.next_run} title={when(p.next_run)}>{relative(p.next_run)}</time>
                      </>
                    )}
                  </p>
                </div>
                <div className="flex gap-2">
                  <StartButton program={p} />
                  <Button size="sm" variant="outline" asChild>
                    <Link to={`/programs/${p.id}`} aria-label={`Edit ${p.name || p.src}`}>
                      Edit
                    </Link>
                  </Button>
                  <Button size="icon-sm" variant="ghost" aria-label={`Delete ${p.name || p.src}`} onClick={() => setDeleting(p)}>
                    <Trash2 aria-hidden />
                  </Button>
                </div>
              </div>
              <ol className="mt-3 list-decimal space-y-0.5 pl-5 text-sm marker:text-muted-foreground">
                {p.rules.map((r, i) => (
                  <li key={i}>
                    {r.when?.length ? `If ${r.when.map(describeCond).join(" and ")}, ${describeAction(r)}` : `${i ? "Otherwise" : "Every file"}: ${describeAction(r)}`}
                  </li>
                ))}
              </ol>
            </li>
          ))}
        </ul>
      )}

      <Confirm
        open={!!deleting}
        onOpenChange={(o) => !o && setDeleting(null)}
        title={`Delete ${deleting?.name || "this program"}?`}
        action="Delete program"
        destructive
        onConfirm={() =>
          deleting &&
          del.mutate(deleting.id, {
            onSuccess: () => toast.success("Program deleted"),
            onError: (e) => toast.error("The program was not deleted", { description: e.message }),
          })
        }
      >
        Its schedule stops too. Your media files and past runs are not touched.
      </Confirm>
    </div>
  )
}
