import { expect, test } from "vitest"
import type { Job, RunDetail } from "@/api/client"
import { overallProgress, sortJobs } from "./progress"

const job = (id: number, status: string, pct = 0): Job => ({ id, status, pct, source_path: `/m/${id}`, message: "", updated_at: `2026-01-01T00:00:0${id}Z` })
const run = (total: number, jobs: Job[]) => ({ total, ok: 0, failed: 0, skipped: 0, jobs }) as unknown as RunDetail

test("part-done files count towards progress", () => {
  expect(overallProgress(run(4, [job(1, "done", 1), job(2, "running", 0.5), job(3, "queued")]))).toBe(37.5)
  expect(overallProgress(run(0, []))).toBeNull()
})

test("running files come first, then failures", () => {
  expect(sortJobs([job(1, "skipped"), job(2, "done"), job(3, "failed"), job(4, "running"), job(5, "done")]).map((j) => j.id)).toEqual([4, 3, 5, 2, 1])
})
