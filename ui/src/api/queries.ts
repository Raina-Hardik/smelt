import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { useEffect, useState } from "react"
import { stripAnsi } from "@/lib/format"
import { ApiError, call, client, type ProgramInput, type RunStatus } from "./client"

const POLL = 2000

export const usePrograms = () =>
  useQuery({ queryKey: ["programs"], queryFn: ({ signal }) => call(client.GET("/api/programs", { signal })), refetchInterval: 30_000 })

export const useProgram = (id: string | undefined) =>
  useQuery({
    queryKey: ["programs", id],
    queryFn: ({ signal }) => call(client.GET("/api/programs/{id}", { params: { path: { id: id! } }, signal })),
    enabled: !!id,
    // The form copies this into its own state, so a refetch would be ignored anyway.
    staleTime: 0,
    gcTime: 0,
    refetchOnWindowFocus: false,
  })

export const useStats = () =>
  useQuery({ queryKey: ["stats"], queryFn: ({ signal }) => call(client.GET("/api/stats", { signal })), refetchInterval: 10_000 })

export const useRuns = (query: { limit: number; status?: RunStatus }) =>
  useQuery({
    queryKey: ["runs", query],
    queryFn: ({ signal }) => call(client.GET("/api/runs", { params: { query }, signal })),
    refetchInterval: POLL,
    placeholderData: keepPreviousData,
  })

export const useRun = (id: string) =>
  useQuery({
    queryKey: ["run", id],
    queryFn: ({ signal }) => call(client.GET("/api/runs/{id}", { params: { path: { id } }, signal })),
    refetchInterval: ({ state }) => {
      if (state.error instanceof ApiError && state.error.status === 404) return false
      if (state.data && state.data.status !== "running") return false
      return (state.data?.jobs.length ?? 0) > 2000 ? POLL * 3 : POLL
    },
  })

export const usePreview = (body: ProgramInput) =>
  useQuery({
    queryKey: ["preview", body],
    queryFn: ({ signal }) => call(client.POST("/api/programs/preview", { body, signal })),
    enabled: !!body.src,
    retry: false,
    gcTime: 10_000,
    placeholderData: keepPreviousData,
  })

const LOG_LIMIT = 400_000

/** Follows a run's output until the server says it is complete. */
export function useRunLog(id: string) {
  const [log, setLog] = useState({ text: "", complete: false, missing: false, trimmed: false })
  useEffect(() => {
    const abort = new AbortController()
    let timer: ReturnType<typeof setTimeout>
    let offset = 0
    setLog({ text: "", complete: false, missing: false, trimmed: false })
    const poll = async () => {
      let wait = POLL
      try {
        const chunk = await call(client.GET("/api/runs/{id}/log", { params: { path: { id }, query: { offset } }, signal: abort.signal }))
        offset = chunk.next_offset
        if (chunk.content || chunk.complete) {
          setLog((l) => {
            const text = l.text + stripAnsi(chunk.content)
            return { text: text.slice(-LOG_LIMIT), complete: chunk.complete, missing: false, trimmed: l.trimmed || text.length > LOG_LIMIT }
          })
        }
        if (chunk.complete) return
        if (chunk.content) wait = 300
      } catch (e) {
        if (abort.signal.aborted) return
        if (e instanceof ApiError && e.status === 404) {
          setLog((l) => ({ ...l, missing: true }))
          return
        }
      }
      if (!abort.signal.aborted) timer = setTimeout(poll, wait)
    }
    void poll()
    return () => {
      abort.abort()
      clearTimeout(timer)
    }
  }, [id])
  return log
}

export function useSaveProgram(id?: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: ProgramInput) =>
      id ? call(client.PUT("/api/programs/{id}", { params: { path: { id } }, body })) : call(client.POST("/api/programs", { body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["programs"] }),
  })
}

export function useDeleteProgram() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => call(client.DELETE("/api/programs/{id}", { params: { path: { id } } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["programs"] }),
  })
}

export function useStartProgram() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => call(client.POST("/api/programs/{id}/run", { params: { path: { id } } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["runs"] }),
  })
}

export function useCancelRun() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => call(client.DELETE("/api/runs/{id}", { params: { path: { id } } })),
    onSettled: async (_d, _e, id) => {
      await Promise.all([qc.invalidateQueries({ queryKey: ["run", id] }), qc.invalidateQueries({ queryKey: ["runs"] })])
    },
  })
}

