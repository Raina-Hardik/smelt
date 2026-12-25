import type { ReactNode } from "react"
import { ApiError } from "@/api/client"
import { Button } from "@/components/ui/button"

/** A failed load. Connection failures already have a banner across the page. */
export function LoadError({ error, retry }: { error: Error; retry: () => void }) {
  if (error instanceof ApiError && error.status === 0) return <p className="text-muted-foreground">Waiting for the server.</p>
  return (
    <div role="alert" className="flex flex-wrap items-center gap-3">
      <p className="text-destructive">{error.message}</p>
      <Button variant="outline" size="sm" onClick={retry}>
        Try again
      </Button>
    </div>
  )
}

export function Loading() {
  return <p className="text-muted-foreground">Loading…</p>
}

export function Empty({ children, action }: { children: ReactNode; action?: ReactNode }) {
  return (
    <div className="flex flex-col items-start gap-3 rounded-md border border-dashed border-input px-5 py-6">
      <p className="max-w-prose text-muted-foreground">{children}</p>
      {action}
    </div>
  )
}
