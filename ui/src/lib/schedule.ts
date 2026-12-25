export const SCHEDULES: [cron: string, label: string][] = [
  ["", "Only when I start it"],
  ["0 * * * *", "Every hour"],
  ["0 3 * * *", "Every day at 3:00"],
  ["0 3 * * 6", "Every Saturday at 3:00"],
  ["0 3 1 * *", "On the 1st of every month at 3:00"],
]

export const isPreset = (cron: string) => SCHEDULES.some(([c]) => c === cron)

export const describeSchedule = (cron: string) => SCHEDULES.find(([c]) => c === cron)?.[1] ?? `Schedule ${cron}`
