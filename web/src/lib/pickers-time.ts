export interface TimeValue {
  h: number
  m: number
  s?: number
}

function pad(value: number): string {
  return String(value).padStart(2, '0')
}

// fallow-ignore-next-line complexity
export function normalizeTime(value: TimeValue | Date | string | null | undefined): TimeValue | null {
  if (!value) return null
  if (value instanceof Date) return { h: value.getHours(), m: value.getMinutes(), s: value.getSeconds() }
  if (typeof value === 'object') return { h: value.h, m: value.m, s: value.s ?? 0 }
  return parseTime(value)
}

// fallow-ignore-next-line complexity
export function parseTime(value: string): TimeValue | null {
  const trimmed = value.trim().toLowerCase()
  if (!trimmed) return null
  const compact = /^(\d{1,2})(\d{2})$/.exec(trimmed)
  const match = compact ?? /^(\d{1,2})(?::(\d{1,2}))?(?::(\d{1,2}))?\s*(am|pm)?$/.exec(trimmed)
  if (!match) return null
  let h = Number(match[1])
  const m = Number(match[2] ?? 0)
  const s = Number(match[3] ?? 0)
  const period = compact ? undefined : match[4]
  if (period === 'pm' && h < 12) h += 12
  if (period === 'am' && h === 12) h = 0
  if (h > 23 || m > 59 || s > 59) return null
  return { h, m, s }
}

// fallow-ignore-next-line complexity
export function formatTime(value: TimeValue | null, format: '12h' | '24h' = '24h', showSeconds = false): string {
  if (!value) return ''
  if (format === '12h') {
    const period = value.h >= 12 ? 'PM' : 'AM'
    const hour = value.h % 12 || 12
    return `${pad(hour)}:${pad(value.m)}${showSeconds ? `:${pad(value.s ?? 0)}` : ''} ${period}`
  }
  return `${pad(value.h)}:${pad(value.m)}${showSeconds ? `:${pad(value.s ?? 0)}` : ''}`
}

// fallow-ignore-next-line complexity
export function withTime(date: Date | null, time: TimeValue | null, fallbackEnd = false): Date | null {
  if (!date) return null
  const fallback = fallbackEnd ? { h: 23, m: 59, s: 59 } : { h: 0, m: 0, s: 0 }
  const t = time ?? fallback
  return new Date(date.getFullYear(), date.getMonth(), date.getDate(), t.h, t.m, t.s ?? 0)
}

export function timeOf(date: Date | null | undefined): TimeValue | null {
  return date ? { h: date.getHours(), m: date.getMinutes(), s: date.getSeconds() } : null
}
