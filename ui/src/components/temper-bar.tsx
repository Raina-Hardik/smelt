/** Progress along the tempering colours; the colour at the edge shows how far along it is. */
export function TemperBar({ value, label, thin }: { value: number; label: string; thin?: boolean }) {
  const pct = Math.min(100, Math.max(0, value))
  return (
    <div
      role="progressbar"
      aria-label={label}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={Math.round(pct)}
      className={`w-full overflow-hidden rounded-sm bg-muted ${thin ? "h-1.5" : "h-3"}`}
    >
      <div
        className="h-full transition-[clip-path] duration-700 ease-out"
        style={{ backgroundImage: "var(--temper)", clipPath: `inset(0 ${100 - pct}% 0 0)` }}
      />
    </div>
  )
}
