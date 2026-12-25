import "./index.css"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { StrictMode } from "react"
import { createRoot } from "react-dom/client"
import { createBrowserRouter, Link, RouterProvider } from "react-router"
import { App } from "./app"
import { Dashboard } from "./pages/dashboard"
import { History } from "./pages/history"
import { ProgramFormPage } from "./pages/program-form"
import { Programs } from "./pages/programs"
import { RunDetailPage } from "./pages/run-detail"

const queryClient = new QueryClient({ defaultOptions: { queries: { retry: 1, networkMode: "always" }, mutations: { networkMode: "always" } } })

const router = createBrowserRouter([
  {
    element: <App />,
    children: [
      { index: true, element: <Dashboard /> },
      { path: "programs", element: <Programs /> },
      { path: "programs/new", element: <ProgramFormPage /> },
      { path: "programs/:id", element: <ProgramFormPage /> },
      { path: "runs/:id", element: <RunDetailPage /> },
      { path: "history", element: <History /> },
      {
        path: "*",
        element: (
          <p>
            There is no page here. <Link to="/" className="text-primary underline">Open the dashboard</Link>
          </p>
        ),
      },
    ],
  },
])

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  </StrictMode>,
)
