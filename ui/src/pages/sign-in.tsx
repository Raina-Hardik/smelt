import { useQueryClient } from "@tanstack/react-query"
import { type FormEvent, useState } from "react"
import { call, client, token } from "@/api/client"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"

export function SignIn() {
  const [value, setValue] = useState("")
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)
  const qc = useQueryClient()

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    token.set(value.trim())
    try {
      await call(client.GET("/api/stats"))
      await qc.resetQueries()
    } catch (err) {
      const status = (err as { status?: number }).status
      setError(status === 401 ? "That token doesn't match. Check SMELT_API_TOKEN on the server." : (err as Error).message)
      token.clear()
      setBusy(false)
    }
  }

  return (
    <main className="mx-auto max-w-sm px-4 pt-[18vh]">
      <form onSubmit={submit} className="space-y-5">
        <h1>Sign in to smelt</h1>
        <div className="space-y-1.5">
          <Label htmlFor="token">API token</Label>
          <Input id="token" type="password" autoComplete="current-password" autoFocus required aria-describedby="token-hint" aria-invalid={!!error} value={value} onChange={(e) => setValue(e.target.value)} />
          <p id="token-hint" className="text-sm text-muted-foreground">
            The SMELT_API_TOKEN the server was started with. This browser remembers it.
          </p>
        </div>
        {error && (
          <p role="alert" className="text-sm text-destructive">
            {error}
          </p>
        )}
        <Button type="submit" disabled={busy}>
          Sign in
        </Button>
      </form>
    </main>
  )
}
