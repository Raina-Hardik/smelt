import { expect, test } from "vitest"
import { bytes, count, duration, relative, splitPath, stripAnsi } from "./format"

test("bytes", () => {
  expect([0, 999, 1500, 123_456_789, -2_000_000].map(bytes)).toEqual(["0 B", "999 B", "1.5 KB", "123 MB", "-2.0 MB"])
})
test("duration", () => {
  expect([0, 59_000, 61_000, 3_660_000, 90_000_000].map(duration)).toEqual(["0s", "59s", "1m 1s", "1h 1m", "1d 1h"])
})
test("relative", () => {
  const now = Date.parse("2026-01-02T12:00:00Z")
  expect(relative("2026-01-02T11:59:50Z", now)).toBe("just now")
  expect(relative("2026-01-02T09:00:00Z", now)).toBe("3 hours ago")
  expect(relative("2026-01-02T12:30:00Z", now)).toBe("in 30 minutes")
})
test("text helpers", () => {
  expect(count(1, "file")).toBe("1 file")
  expect(count(2, "file")).toBe("2 files")
  expect(splitPath("/m/a/b.mkv")).toEqual(["/m/a", "b.mkv"])
  expect(stripAnsi("\u001b[32mINF\u001b[0m ok")).toBe("INF ok")
})
