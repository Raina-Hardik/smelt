import { type FormEvent, useEffect, useMemo, useState } from "react"
import { Link, useNavigate, useParams } from "react-router"
import { toast } from "sonner"
import { ApiError, type Program, type ProgramInput } from "@/api/client"
import { usePreview, useProgram, useSaveProgram } from "@/api/queries"
import { Confirm } from "@/components/confirm"
import { Empty, LoadError, Loading } from "@/components/feedback"
import { fromDraft, newRule, RuleBuilder, toDraft } from "@/components/rule-builder"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select"
import { replacesOriginals } from "@/lib/rules"
import { isPreset, SCHEDULES } from "@/lib/schedule"

export function ProgramFormPage() {
  const { id } = useParams()
  const program = useProgram(id)
  if (!id) return <ProgramForm key="new" />
  if (program.data) return <ProgramForm key={id} program={program.data} />
  if (program.error instanceof ApiError && program.error.status === 404) {
    return (
      <Empty
        action={
          <Button asChild variant="outline">
            <Link to="/programs">Open programs</Link>
          </Button>
        }
      >
        This program no longer exists.
      </Empty>
    )
  }
  return program.error ? <LoadError error={program.error} retry={() => void program.refetch()} /> : <Loading />
}

function ProgramForm({ program }: { program?: Program }) {
  const [name, setName] = useState(program?.name ?? "")
  const [src, setSrc] = useState(program?.src ?? "")
  const [ext, setExt] = useState((program?.ext ?? ["mkv", "mp4", "avi"]).join(", "))
  const [workers, setWorkers] = useState(String(program?.workers ?? 1))
  const [schedule, setSchedule] = useState(program?.schedule ?? "")
  const [custom, setCustom] = useState(!isPreset(program?.schedule ?? ""))
  const [rules, setRules] = useState(() => program?.rules.map(toDraft) ?? [newRule()])
  const [asking, setAsking] = useState(false)
  const save = useSaveProgram(program?.id)
  const navigate = useNavigate()

  const body = useMemo<ProgramInput>(
    () => ({
      name: name.trim(),
      src: src.trim(),
      ext: ext.split(/[\s,]+/).map((e) => e.replace(/^\./, "")).filter(Boolean),
      workers: Number(workers) || 1,
      schedule: schedule.trim(),
      rules: rules.map(fromDraft),
    }),
    [name, src, ext, workers, schedule, rules],
  )

  const commit = () =>
    save.mutate(body, {
      onSuccess: () => {
        toast.success("Program saved")
        navigate("/programs")
      },
    })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (body.schedule && replacesOriginals(body.rules ?? [])) setAsking(true)
    else commit()
  }

  return (
    <form onSubmit={submit} className="space-y-10">
      <h1>{program ? `Edit ${program.name || "program"}` : "New program"}</h1>

      <section className="grid max-w-3xl gap-5 sm:grid-cols-2">
        <Field id="name" label="Name">
          <Input id="name" required value={name} onChange={(e) => setName(e.target.value)} />
        </Field>
        <Field id="src" label="Folder" hint="Path on the machine running smelt, including subfolders">
          <Input id="src" required spellCheck={false} placeholder="/mnt/media" aria-describedby="src-hint" value={src} onChange={(e) => setSrc(e.target.value)} />
        </Field>
        <Field id="ext" label="File types">
          <Input id="ext" required spellCheck={false} value={ext} onChange={(e) => setExt(e.target.value)} />
        </Field>
        <Field id="workers" label="Files at once" hint="1 suits most GPUs and small servers">
          <Input id="workers" type="number" min={1} max={64} required aria-describedby="workers-hint" value={workers} onChange={(e) => setWorkers(e.target.value)} />
        </Field>
        <Field id="schedule" label="Schedule">
          <div className="[&>div]:w-full">
            <NativeSelect
              id="schedule"
              value={custom ? "custom" : schedule}
              onChange={(e) => {
                setCustom(e.target.value === "custom")
                if (e.target.value !== "custom") setSchedule(e.target.value)
              }}
            >
              {SCHEDULES.map(([cron, label]) => (
                <NativeSelectOption key={cron} value={cron}>
                  {label}
                </NativeSelectOption>
              ))}
              <NativeSelectOption value="custom">Custom</NativeSelectOption>
            </NativeSelect>
          </div>
        </Field>
        {custom && (
          <Field id="cron" label="Cron expression" hint="minute, hour, day, month, weekday, in the server's time zone">
            <Input id="cron" required spellCheck={false} className="font-mono" placeholder="30 2 * * 1-5" aria-describedby="cron-hint" value={schedule} onChange={(e) => setSchedule(e.target.value)} />
          </Field>
        )}
      </section>

      <section aria-labelledby="rules" className="space-y-4">
        <div>
          <h2 id="rules">Rules</h2>
          <p className="max-w-prose text-muted-foreground">Each file gets the first rule that matches it. Files that match no rule are left alone.</p>
        </div>
        <RuleBuilder rules={rules} onChange={setRules} />
      </section>

      <Preview body={body} />

      <div className="sticky bottom-0 -mx-4 flex flex-wrap items-center gap-3 border-t bg-background px-4 py-3">
        <Button type="submit" disabled={save.isPending || rules.length === 0}>
          Save program
        </Button>
        <Button asChild variant="ghost">
          <Link to="/programs">Discard changes</Link>
        </Button>
        {rules.length === 0 && <p className="text-sm text-muted-foreground">Add at least one rule to save.</p>}
        {save.error && (
          <p role="alert" className="text-sm text-destructive">
            {save.error.message}
          </p>
        )}
      </div>

      <Confirm open={asking} onOpenChange={setAsking} title="Replace original files on a schedule?" action="Save and replace files" destructive onConfirm={commit}>
        This program will replace the original files in {body.src} every time it runs, without asking again. This can't be undone.
      </Confirm>
    </form>
  )
}

function Preview({ body }: { body: ProgramInput }) {
  const [settled, setSettled] = useState(body)
  useEffect(() => {
    const t = setTimeout(() => setSettled(body), 400)
    return () => clearTimeout(t)
  }, [body])
  const preview = usePreview(settled)
  return (
    <section aria-labelledby="preview" className="space-y-3">
      <div>
        <h2 id="preview">Script preview</h2>
        <p className="max-w-prose text-muted-foreground">Exactly what will run. It updates as you edit.</p>
      </div>
      {!settled.src ? (
        <p className="text-muted-foreground">Enter a folder to see the script.</p>
      ) : preview.error ? (
        <p role="alert" className="text-destructive">
          {preview.error.message}
        </p>
      ) : (
        preview.data && (
          <pre tabIndex={0} className="max-h-96 overflow-auto rounded-md border bg-card p-4 font-mono text-xs leading-relaxed">
            <Script text={preview.data.script} />
          </pre>
        )
      )}
    </section>
  )
}

function Script({ text }: { text: string }) {
  return text.split("\n").map((line, i) => (
    <span key={i} className={line.trimStart().startsWith("#") ? "text-muted-foreground" : undefined}>
      {line}
      {"\n"}
    </span>
  ))
}

function Field({ id, label, hint, children }: { id: string; label: string; hint?: string; children: React.ReactNode }) {
  return (
    <div className="space-y-1.5">
      <Label htmlFor={id}>{label}</Label>
      {children}
      {hint && (
        <p id={`${id}-hint`} className="text-xs text-muted-foreground">
          {hint}
        </p>
      )}
    </div>
  )
}
