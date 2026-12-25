import createClient from "openapi-fetch"
import type { components, paths } from "./schema"

export type Program = components["schemas"]["Program"]
export type ProgramInput = components["schemas"]["ProgramInput"]
export type Run = components["schemas"]["Run"]
export type RunDetail = components["schemas"]["RunDetail"]
export type Job = components["schemas"]["Job"]
export type RunStatus = Run["status"]

const TOKEN_KEY = "smelt.token"

export const token = {
  get: () => localStorage.getItem(TOKEN_KEY) ?? "",
  set: (t: string) => localStorage.setItem(TOKEN_KEY, t),
  clear: () => localStorage.removeItem(TOKEN_KEY),
}

export class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message)
  }
}

export const client = createClient<paths>({ baseUrl: "" })
client.use({
  onRequest({ request }) {
    const t = token.get()
    if (t) request.headers.set("Authorization", `Bearer ${t}`)
    return request
  },
})

/** Unwraps a response, turning every failure into an ApiError (status 0 = unreachable). */
export async function call<T>(p: Promise<{ data?: T; error?: unknown; response: Response }>): Promise<T> {
  let r: Awaited<typeof p>
  try {
    r = await p
  } catch (e) {
    if (e instanceof DOMException && e.name === "AbortError") throw e
    throw new ApiError(0, "Can't reach smelt serve.")
  }
  if (!r.response.ok) {
    const body = r.error as { error?: string } | string | undefined
    const message = typeof body === "object" ? body?.error : undefined
    throw new ApiError(r.response.status, message ?? `The server answered ${r.response.status}.`)
  }
  return r.data as T
}
