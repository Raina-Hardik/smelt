import { expect, test } from "vitest"
import { parseLogLine } from "./log"

test("smelt's JSON lines become a message and its details", () => {
  const l = parseLogLine('{"level":"error","file":"/m/a.mkv","error":"exit 1","run_id":"x","time":"2026-12-26T00:04:37+05:30","message":"failed"}')
  expect(l).toMatchObject({ level: "error", message: "failed", details: "/m/a.mkv, error: exit 1" })
  expect(l.time).toMatch(/^\d\d:\d\d:\d\d$/)
})

test("anything else is shown as it is", () => {
  expect(parseLogLine("Error: no such file")).toEqual({ message: "Error: no such file" })
  expect(parseLogLine('{"level":"inf')).toEqual({ message: '{"level":"inf' })
  expect(parseLogLine('{"a":1}')).toMatchObject({ message: '{"a":1}' })
})
