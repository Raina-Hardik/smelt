import { useQuery, useQueryClient } from "@tanstack/react-query"
import { NavLink, Outlet } from "react-router"
import { ApiError, call, client, token } from "@/api/client"
import { Button } from "@/components/ui/button"
import { Toaster } from "@/components/ui/sonner"
import { SignIn } from "@/pages/sign-in"

export function App() {
  const qc = useQueryClient()
  // Doubles as the connection check, so a 401 or an outage shows up everywhere.
  const session = useQuery({
    queryKey: ["session"],
    queryFn: ({ signal }) => call(client.GET("/api/stats", { signal })).then(() => true),
    refetchInterval: 5000,
    retry: false,
  })
  const status = session.error instanceof ApiError ? session.error.status : undefined

  if (status === 401) return <SignIn />
  if (session.isPending) return null

  return (
    <>
      <a href="#main" className="sr-only focus:not-sr-only focus:absolute focus:z-10 focus:bg-card focus:p-2">
        Skip to content
      </a>
      <header className="border-b bg-card">
        <div className="mx-auto flex max-w-6xl flex-wrap items-center gap-x-8 gap-y-1 px-4 py-2 sm:px-6">
          <NavLink to="/" className="text-xl font-bold">
            smelt
          </NavLink>
          <nav aria-label="Main" className="flex flex-1 items-center gap-1 text-sm max-sm:order-last max-sm:basis-full max-sm:-mx-3">
            {[
              ["/", "Dashboard"],
              ["/programs", "Programs"],
              ["/history", "History"],
            ].map(([to, label]) => (
              <NavLink key={to} to={to} end={to === "/"} className="rounded-md px-3 py-1.5 font-medium text-muted-foreground hover:text-foreground aria-[current=page]:bg-accent aria-[current=page]:text-foreground">
                {label}
              </NavLink>
            ))}
          </nav>
          <div className="-mr-3 ml-auto flex items-center gap-1 text-sm">
            <a href="/docs" className="px-3 py-1.5 text-muted-foreground hover:text-foreground">
              API
            </a>
            {token.get() && (
              <Button
                variant="ghost"
                size="sm"
                onClick={() => {
                  token.clear()
                  void qc.resetQueries()
                }}
              >
                Sign out
              </Button>
            )}
          </div>
        </div>
      </header>
      {session.error && (
        <p role="alert" className="border-b border-destructive px-4 py-2 text-center text-sm text-destructive">
          {status === 0 ? "Can't reach smelt serve. Retrying every few seconds." : session.error.message}
        </p>
      )}
      <main id="main" className="mx-auto max-w-6xl px-4 py-8 sm:px-6 sm:py-10">
        <Outlet />
      </main>
      <Toaster position="bottom-right" />
    </>
  )
}
