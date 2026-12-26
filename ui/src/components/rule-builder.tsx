import { ArrowDown, ArrowUp, Plus, X } from "lucide-react"
import { useId, type ReactNode } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select"
import { buildArgs, type Cond, type Field, FIELDS, type Op, opLabel, parseArgs, type Rule, type TranscodeOptions } from "@/lib/rules"

/** A rule with a stable key, so reordering keeps focus and half-typed text. */
export interface DraftRule {
  key: string
  when: (Cond & { key: string })[]
  cmd: Rule["do"]["cmd"]
  options: TranscodeOptions
}

const key = () => Math.random().toString(36).slice(2)

export const toDraft = (r: Rule): DraftRule => ({
  key: key(),
  when: (r.when ?? []).map((c) => ({ ...c, key: key() })),
  cmd: r.do.cmd,
  options: parseArgs(r.do.args),
})

export const fromDraft = (d: DraftRule): Rule => ({
  when: d.when.map(({ field, op, value }) => ({ field, op, value: value.trim() })),
  do: { cmd: d.cmd, args: d.cmd === "transcode" ? buildArgs(d.options) : [] },
})

const newCond = (): DraftRule["when"][number] => ({ key: key(), field: "codec", op: "ne", value: "hevc" })

export const newRule = (): DraftRule => ({ key: key(), when: [newCond()], cmd: "transcode", options: parseArgs(["--codec", "h265", "--crf", "23"]) })

export function RuleBuilder({ rules, onChange }: { rules: DraftRule[]; onChange: (r: DraftRule[]) => void }) {
  const update = (i: number, patch: Partial<DraftRule>) => onChange(rules.map((r, j) => (j === i ? { ...r, ...patch } : r)))
  const move = (i: number, by: number) => {
    const next = [...rules]
    ;[next[i], next[i + by]] = [next[i + by], next[i]]
    onChange(next)
  }
  const catchAll = rules.findIndex((r) => r.when.length === 0)

  return (
    <div className="space-y-4">
      <ol className="space-y-4">
        {rules.map((r, i) => (
          <li key={r.key} className="rounded-lg border bg-card">
            <div className="flex items-center justify-between gap-2 border-b py-2 pr-2 pl-4">
              <h3 className="font-semibold">Rule {i + 1}</h3>
              <div className="flex">
                <Button type="button" size="icon-sm" variant="ghost" disabled={i === 0} aria-label={`Move rule ${i + 1} up`} onClick={() => move(i, -1)}>
                  <ArrowUp aria-hidden />
                </Button>
                <Button type="button" size="icon-sm" variant="ghost" disabled={i === rules.length - 1} aria-label={`Move rule ${i + 1} down`} onClick={() => move(i, 1)}>
                  <ArrowDown aria-hidden />
                </Button>
                <Button type="button" size="icon-sm" variant="ghost" aria-label={`Remove rule ${i + 1}`} onClick={() => onChange(rules.filter((_, j) => j !== i))}>
                  <X aria-hidden />
                </Button>
              </div>
            </div>
            <div className="space-y-4 p-4">
              {catchAll >= 0 && catchAll < i && (
                <p className="text-sm text-destructive">
                  This rule never runs: rule {catchAll + 1} already matches every file. Move it above rule {catchAll + 1}.
                </p>
              )}
              <Conditions conds={r.when} onChange={(when) => update(i, { when })} />
              <Action rule={r} onChange={(patch) => update(i, patch)} />
            </div>
          </li>
        ))}
      </ol>
      <Button type="button" variant="outline" onClick={() => onChange([...rules, newRule()])}>
        <Plus aria-hidden />
        Add rule
      </Button>
    </div>
  )
}

function Conditions({ conds, onChange }: { conds: DraftRule["when"]; onChange: (c: DraftRule["when"]) => void }) {
  const update = (i: number, patch: Partial<Cond>) => onChange(conds.map((c, j) => (j === i ? { ...c, ...patch } : c)))
  return (
    <div className="space-y-2">
      {conds.length === 0 && <p className="text-sm">Every file</p>}
      {conds.map((c, i) => {
        const info = FIELDS[c.field]
        const known = info.options?.some(([v]) => v === c.value)
        return (
          <div key={c.key} role="group" aria-label={`Condition ${i + 1}`} className="flex flex-wrap items-center gap-2">
            <span className="w-7 text-sm text-muted-foreground">{i ? "and" : "If"}</span>
            <NativeSelect
              aria-label="Property"
              value={c.field}
              onChange={(e) => {
                const field = e.target.value as Field
                update(i, { field, op: FIELDS[field].ops[0], value: FIELDS[field].initial })
              }}
            >
              {Object.entries(FIELDS).map(([f, x]) => (
                <NativeSelectOption key={f} value={f}>
                  {x.label}
                </NativeSelectOption>
              ))}
            </NativeSelect>
            <NativeSelect aria-label="Comparison" value={c.op} onChange={(e) => update(i, { op: e.target.value as Op })}>
              {info.ops.map((op) => (
                <NativeSelectOption key={op} value={op}>
                  {opLabel(c.field, op)}
                </NativeSelectOption>
              ))}
            </NativeSelect>
            {info.options ? (
              <NativeSelect aria-label="Value" value={c.value} onChange={(e) => update(i, { value: e.target.value })}>
                {!known && <NativeSelectOption value={c.value}>{c.value}</NativeSelectOption>}
                {info.options.map(([v, label]) => (
                  <NativeSelectOption key={v} value={v}>
                    {label}
                  </NativeSelectOption>
                ))}
              </NativeSelect>
            ) : (
              <>
                <Input aria-label={`Value, ${info.hint}`} className="w-28" value={c.value} onChange={(e) => update(i, { value: e.target.value })} />
                <span className="text-sm text-muted-foreground">{info.hint}</span>
              </>
            )}
            <Button type="button" size="icon-sm" variant="ghost" aria-label={`Remove condition ${i + 1}`} onClick={() => onChange(conds.filter((_, j) => j !== i))}>
              <X aria-hidden />
            </Button>
          </div>
        )
      })}
      <Button type="button" size="sm" variant="ghost" onClick={() => onChange([...conds, newCond()])}>
        <Plus aria-hidden />
        Add condition
      </Button>
    </div>
  )
}

const PRESETS = ["ultrafast", "superfast", "veryfast", "faster", "fast", "medium", "slow", "slower", "veryslow"]
const PROFILES = ["web", "web-hevc", "archive", "av1", "mobile"]

function Action({ rule, onChange }: { rule: DraftRule; onChange: (p: Partial<DraftRule>) => void }) {
  const id = useId()
  const o = rule.options
  const set = (patch: Partial<TranscodeOptions>) => onChange({ options: { ...o, ...patch } })
  const copying = o.codec === "copy"
  const fallback = o.profile ? "From profile" : "Default"
  return (
    <div className="space-y-4 border-t pt-4">
      <div className="flex items-center gap-2">
        <span className="w-7 text-sm text-muted-foreground">do</span>
        <NativeSelect aria-label="Action" value={rule.cmd} onChange={(e) => onChange({ cmd: e.target.value as DraftRule["cmd"] })}>
          <NativeSelectOption value="transcode">Transcode</NativeSelectOption>
          <NativeSelectOption value="check">Check for damage</NativeSelectOption>
          <NativeSelectOption value="skip">Skip</NativeSelectOption>
        </NativeSelect>
      </div>
      {rule.cmd === "transcode" && (
        <>
          <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
            <Choice id={`${id}-profile`} label="Profile" value={o.profile} none="None" options={PROFILES} onChange={(profile) => set({ profile })} />
            <Choice
              id={`${id}-codec`}
              label="Video codec"
              value={o.codec}
              none={o.profile ? fallback : "Default (H.265)"}
              options={["h265", "av1", "h264", "vp9", "copy"]}
              names={{ h265: "H.265", av1: "AV1", h264: "H.264", vp9: "VP9", copy: "Leave video as it is" }}
              onChange={(codec) => set(codec === "copy" ? { codec, crf: "", preset: "", maxHeight: "" } : { codec })}
            />
            <Labelled id={`${id}-crf`} label="Quality (CRF)" hint="0 to 51, lower is better">
              <Input id={`${id}-crf`} aria-describedby={`${id}-crf-hint`} type="number" min={0} max={51} disabled={copying} placeholder={copying ? "Not used" : fallback} value={o.crf} onChange={(e) => set({ crf: e.target.value })} />
            </Labelled>
            <Choice id={`${id}-preset`} label="Speed preset" value={o.preset} disabled={copying} none={copying ? "Not used" : fallback} options={PRESETS} onChange={(preset) => set({ preset })} />
            <Labelled id={`${id}-al`} label="Keep audio in" hint="such as eng,jpn; empty keeps all">
              <Input id={`${id}-al`} aria-describedby={`${id}-al-hint`} value={o.audioLang} onChange={(e) => set({ audioLang: e.target.value.replaceAll(" ", "") })} />
            </Labelled>
            <Labelled id={`${id}-sl`} label="Keep subtitles in" hint="such as eng; empty keeps all">
              <Input id={`${id}-sl`} aria-describedby={`${id}-sl-hint`} value={o.subLang} onChange={(e) => set({ subLang: e.target.value.replaceAll(" ", "") })} />
            </Labelled>
            <Labelled id={`${id}-mh`} label="Limit height to" hint="such as 1080; smaller video is never enlarged">
              <Input id={`${id}-mh`} aria-describedby={`${id}-mh-hint`} type="number" min={144} step={2} disabled={copying} placeholder={copying ? "Not used" : o.profile ? fallback : "No limit"} value={o.maxHeight} onChange={(e) => set({ maxHeight: e.target.value })} />
            </Labelled>
            <div className="sm:col-span-2 lg:col-span-1">
              <Labelled id={`${id}-other`} label="Other flags" hint="any smelt transcode flag, such as --audio-codec aac">
                <Input id={`${id}-other`} aria-describedby={`${id}-other-hint`} spellCheck={false} className="font-mono" value={o.other} onChange={(e) => set({ other: e.target.value })} />
              </Labelled>
            </div>
          </div>
          <label className="flex items-start gap-2 text-sm">
            <input type="checkbox" className="mt-0.5 size-4 accent-primary" checked={o.onlyIfSmaller} onChange={(e) => set({ onlyIfSmaller: e.target.checked })} />
            <span>
              Only keep files that got smaller
              <span className="block text-muted-foreground">If the new file isn't smaller, it is discarded and the original stays as it was.</span>
            </span>
          </label>
          <label className="flex items-start gap-2 text-sm">
            <input type="checkbox" className="mt-0.5 size-4 accent-primary" checked={o.inplace} onChange={(e) => set({ inplace: e.target.checked })} />
            <span>
              Replace the original files
              <span className="block text-muted-foreground">
                {o.inplace ? "Originals are deleted once the new file is verified. This can't be undone." : "New files are written next to the originals."}
              </span>
            </span>
          </label>
        </>
      )}
    </div>
  )
}

function Labelled({ id, label, hint, children }: { id: string; label: string; hint?: string; children: ReactNode }) {
  return (
    <div className="space-y-1.5">
      <Label htmlFor={id}>{label}</Label>
      {children}
      {hint && (
        <p id={`${id}-hint`} className="text-xs text-muted-foreground">
          {hint}
        </p>
      )}
    </div>
  )
}

interface ChoiceProps {
  id: string
  label: string
  value: string
  none: string
  options: string[]
  names?: Record<string, string>
  disabled?: boolean
  onChange: (v: string) => void
}

function Choice({ id, label, value, none, options, names, disabled, onChange }: ChoiceProps) {
  return (
    <Labelled id={id} label={label}>
      <div className="[&>div]:w-full">
        <NativeSelect id={id} disabled={disabled} value={value} onChange={(e) => onChange(e.target.value)}>
          <NativeSelectOption value="">{none}</NativeSelectOption>
          {value && !options.includes(value) && <NativeSelectOption value={value}>{value}</NativeSelectOption>}
          {options.map((v) => (
            <NativeSelectOption key={v} value={v}>
              {names?.[v] ?? v}
            </NativeSelectOption>
          ))}
        </NativeSelect>
      </div>
    </Labelled>
  )
}
