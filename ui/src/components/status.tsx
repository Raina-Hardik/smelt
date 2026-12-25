import { Ban, Check, CircleDashed, LoaderCircle, SkipForward, X } from "lucide-react"

const STATUS = {
  running: { label: "Running", icon: LoaderCircle, tone: "text-foreground" },
  queued: { label: "Waiting", icon: CircleDashed, tone: "text-muted-foreground" },
  done: { label: "Done", icon: Check, tone: "text-primary" },
  failed: { label: "Failed", icon: X, tone: "text-destructive" },
  cancelled: { label: "Cancelled", icon: Ban, tone: "text-muted-foreground" },
  skipped: { label: "Skipped", icon: SkipForward, tone: "text-muted-foreground" },
}

export function Status({ value }: { value: string }) {
  const s = STATUS[value as keyof typeof STATUS] ?? { label: value, icon: CircleDashed, tone: "" }
  return (
    <span className={`inline-flex items-center gap-1.5 text-sm font-medium whitespace-nowrap ${s.tone}`}>
      <s.icon aria-hidden className="size-4 shrink-0" />
      {s.label}
    </span>
  )
}
