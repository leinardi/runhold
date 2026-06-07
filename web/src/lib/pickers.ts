export interface TimeValue {
  h: number
  m: number
  s?: number
}

export interface DateRangeValue {
  from: Date | null
  to: Date | null
}

export interface RangePreset {
  key: string
  label: string
  getRange: () => DateRangeValue
  disabled?: boolean
}

const monthShort = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']
const monthLong = [
  'January',
  'February',
  'March',
  'April',
  'May',
  'June',
  'July',
  'August',
  'September',
  'October',
  'November',
  'December',
]
const dayNarrow = ['S', 'M', 'T', 'W', 'T', 'F', 'S']

// fallow-ignore-next-line complexity
export function toDate(value: Date | string | number | null | undefined): Date | null {
  if (value == null || value === '') return null
  if (value instanceof Date) return Number.isNaN(value.getTime()) ? null : new Date(value)
  const parsed = new Date(value)
  return Number.isNaN(parsed.getTime()) ? null : parsed
}

export function startOfDay(value: Date): Date {
  return new Date(value.getFullYear(), value.getMonth(), value.getDate())
}

function endOfDay(value: Date): Date {
  return new Date(value.getFullYear(), value.getMonth(), value.getDate(), 23, 59, 59, 999)
}

export function addDays(value: Date, days: number): Date {
  const next = new Date(value)
  next.setDate(next.getDate() + days)
  return next
}

export function addMonths(value: Date, months: number): Date {
  return new Date(value.getFullYear(), value.getMonth() + months, 1)
}

// fallow-ignore-next-line complexity
export function isSameDay(a: Date | null | undefined, b: Date | null | undefined): boolean {
  return Boolean(
    a && b && a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth() && a.getDate() === b.getDate(),
  )
}

// fallow-ignore-next-line complexity
export function clampDate(value: Date, min?: Date | null, max?: Date | null): Date {
  if (min && value < min) return new Date(min)
  if (max && value > max) return new Date(max)
  return new Date(value)
}

export function monthGrid(month: Date, firstDayOfWeek = 0): Date[][] {
  const first = new Date(month.getFullYear(), month.getMonth(), 1)
  const offset = (first.getDay() - firstDayOfWeek + 7) % 7
  const cursor = addDays(first, -offset)
  return Array.from({ length: 6 }, (_, week) => (
    Array.from({ length: 7 }, (_, day) => addDays(cursor, week * 7 + day))
  ))
}

export function daysForWeek(firstDayOfWeek = 0): string[] {
  return Array.from({ length: 7 }, (_, index) => dayNarrow[(index + firstDayOfWeek) % 7] ?? '')
}

export function monthName(month: Date): string {
  return `${monthLong[month.getMonth()]} ${month.getFullYear()}`
}

function pad(value: number): string {
  return String(value).padStart(2, '0')
}

export function formatDate(value: Date | null, format = 'MMM D, YYYY'): string {
  if (!value) return ''
  return format
    .replace('YYYY', String(value.getFullYear()))
    .replace('MMM', monthShort[value.getMonth()] ?? '')
    .replace('MM', pad(value.getMonth() + 1))
    .replace('DD', pad(value.getDate()))
    .replace('D', String(value.getDate()))
    .replace('HH', pad(value.getHours()))
    .replace('mm', pad(value.getMinutes()))
}

// fallow-ignore-next-line complexity
export function parseDate(value: string): Date | null {
  const trimmed = value.trim()
  if (!trimmed) return null
  const iso = /^(\d{4})-(\d{1,2})-(\d{1,2})$/.exec(trimmed)
  if (iso) return validDate(Number(iso[1]), Number(iso[2]) - 1, Number(iso[3]))
  const slash = /^(\d{1,2})[/-](\d{1,2})[/-](\d{2,4})$/.exec(trimmed)
  if (slash) {
    const year = Number(slash[3]) < 100 ? 2000 + Number(slash[3]) : Number(slash[3])
    return validDate(year, Number(slash[1]) - 1, Number(slash[2]))
  }
  return toDate(trimmed)
}

function validDate(year: number, month: number, day: number): Date | null {
  const date = new Date(year, month, day)
  if (date.getFullYear() !== year || date.getMonth() !== month || date.getDate() !== day) return null
  return date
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

// fallow-ignore-next-line complexity
export function resolvePreset(preset: string | RangePreset): RangePreset {
  if (typeof preset !== 'string') return preset
  const duration = {
    '15m': ['Last 15 minutes', 15 * 60_000],
    '1h': ['Last 1 hour', 60 * 60_000],
    '6h': ['Last 6 hours', 6 * 60 * 60_000],
    '24h': ['Last 24 hours', 24 * 60 * 60_000],
    '7d': ['Last 7 days', 7 * 24 * 60 * 60_000],
    '30d': ['Last 30 days', 30 * 24 * 60 * 60_000],
  }[preset] as [string, number] | undefined
  if (duration) {
    return {
      key: preset,
      label: duration[0],
      getRange: () => ({ from: new Date(Date.now() - duration[1]), to: new Date() }),
    }
  }
  if (preset === 'today') return { key: preset, label: 'Today', getRange: () => ({ from: startOfDay(new Date()), to: new Date() }) }
  if (preset === 'yesterday') {
    return {
      key: preset,
      label: 'Yesterday',
      getRange: () => {
        const yesterday = addDays(new Date(), -1)
        return { from: startOfDay(yesterday), to: endOfDay(yesterday) }
      },
    }
  }
  return { key: preset, label: preset, getRange: () => ({ from: null, to: null }) }
}

// fallow-ignore-next-line complexity
export function humanDuration(ms: number): string {
  const minutes = Math.max(0, Math.round(ms / 60_000))
  if (minutes < 60) return `${minutes} min range`
  const hours = Math.floor(minutes / 60)
  const remainingMinutes = minutes % 60
  if (hours < 48) return `${hours}h${remainingMinutes ? ` ${remainingMinutes}m` : ''} range`
  const days = Math.floor(hours / 24)
  const remainingHours = hours % 24
  return `${days}d${remainingHours ? ` ${remainingHours}h` : ''} range`
}
