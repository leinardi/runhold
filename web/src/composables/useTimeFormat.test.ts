/*
 * This file is part of Runhold.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * Runhold is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * Runhold is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
 */

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { ref } from 'vue'
import { useRelativeTime, useDateTime, formatDateTime, formatDateTimeWithZone, formatRelative, formatUptime, formatLocalStamp, formatUtcDate, formatUtcStamp } from './useTimeFormat'
import { datetimeFormats, i18n } from '@/i18n'
import '@/test/inLocale'
import { inUiLocale, useBrowserLocale } from '@/test/browserLocale'

describe('useTimeFormat utility and composables', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-06-07T12:00:00Z'))
  })

  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
  })

  describe('formatDateTime', () => {
    it('formats a date correctly', () => {
      const date = new Date('2026-06-07T12:00:00Z')
      expect(formatDateTime(date)).toContain('2026')
    })
  })

  describe('formatDateTimeWithZone', () => {
    it('names the timezone, in the UI locale whatever the browser speaks', () => {
      useBrowserLocale('it-IT')
      const iso = '2026-10-16T12:00:00Z'

      expect(formatDateTimeWithZone(iso)).toBe(inUiLocale(iso, datetimeFormats.en.withZone))
      expect(formatDateTimeWithZone(iso)).toContain('Oct')
      expect(formatDateTimeWithZone(iso)).not.toContain('ott')
    })
  })

  // An English console reads its dates in English, even in an Italian browser (QA-33).
  describe('under a non-English browser locale', () => {
    it('spells absolute times in the UI locale', () => {
      useBrowserLocale('it-IT')
      const iso = '2026-10-16T14:05:30Z'

      expect(formatDateTime(iso)).toBe(inUiLocale(iso, datetimeFormats.en.dateTime))
      expect(formatDateTime(iso)).not.toBe(new Date(iso).toLocaleString())
    })

    it('reads a time still to come from the catalog', () => {
      useBrowserLocale('it-IT')
      const base = new Date('2026-06-07T12:00:00Z').getTime()

      expect(formatRelative(base + 3 * 3600 * 1000, base)).toBe('in 3h')
    })
  })

  describe('formatRelative', () => {
    it('returns "now" for current time', () => {
      const now = new Date('2026-06-07T12:00:00Z').getTime()
      expect(formatRelative(now, now)).toBe('now')
    })

    it('returns minutes ago', () => {
      const base = new Date('2026-06-07T12:00:00Z').getTime()
      const past = base - 5 * 60 * 1000 // 5 mins ago
      expect(formatRelative(past, base)).toBe('5m ago')
    })

    it('returns hours ago', () => {
      const base = new Date('2026-06-07T12:00:00Z').getTime()
      const past = base - 3 * 3600 * 1000 // 3 hours ago
      expect(formatRelative(past, base)).toBe('3h ago')
    })

    it('returns days ago', () => {
      const base = new Date('2026-06-07T12:00:00Z').getTime()
      const past = base - 2 * 24 * 3600 * 1000 // 2 days ago
      expect(formatRelative(past, base)).toBe('2d ago')
    })

    // A next run is still to come: it reads as how far ahead it is, not as "now".
    it('returns the time still to come for a future timestamp', () => {
      const base = new Date('2026-06-07T12:00:00Z').getTime()
      expect(formatRelative(base + 5 * 60 * 1000, base)).toBe('in 5m')
      expect(formatRelative(base + (11 * 60 + 55) * 60 * 1000, base)).toBe('in 12h')
      expect(formatRelative(base + 86 * 3600 * 1000, base)).toBe('in 4d')
    })

    it('still reads a timestamp under a minute ahead as "now"', () => {
      const base = new Date('2026-06-07T12:00:00Z').getTime()
      expect(formatRelative(base + 30 * 1000, base)).toBe('now')
    })
  })

  describe('useDateTime', () => {
    it('returns null for null/undefined', () => {
      const formatted = useDateTime(null)
      expect(formatted.value).toBeNull()
    })

    it('reacts to changes in input Ref', () => {
      const dateRef = ref<string | null>('2026-06-07T12:00:00Z')
      const formatted = useDateTime(dateRef)
      expect(formatted.value).toContain('2026')

      dateRef.value = null
      expect(formatted.value).toBeNull()
    })
  })

  describe('useRelativeTime', () => {
    it('returns null for null/undefined', () => {
      const formatted = useRelativeTime(null)
      expect(formatted.value).toBeNull()
    })

    it('reacts to time passing (ticking)', () => {
      const baseTime = new Date('2026-06-07T12:00:00Z').getTime()
      const formatted = useRelativeTime(baseTime)

      expect(formatted.value).toBe('now')

      // Fast-forward 1 minute
      vi.advanceTimersByTime(60 * 1000)
      expect(formatted.value).toBe('1m ago')

      // Fast-forward 59 minutes
      vi.advanceTimersByTime(59 * 60 * 1000)
      expect(formatted.value).toBe('1h ago')
    })

    it('counts an age under a minute in seconds, and moves every second, when asked', () => {
      const formatted = useRelativeTime(new Date('2026-06-07T12:00:00Z').getTime(), { seconds: true })

      expect(formatted.value).toBe('now')
      vi.advanceTimersByTime(40 * 1000)
      expect(formatted.value).toBe('40s ago')
      vi.advanceTimersByTime(20 * 1000)
      expect(formatted.value).toBe('1m ago')
    })

    it('ticks on a minute interval, not every animation frame', () => {
      // useNow's own default scheduler is requestAnimationFrame: every relative timestamp on a
      // page would re-render each frame for a label that only changes once a minute.
      const raf = vi.spyOn(window, 'requestAnimationFrame')
      useRelativeTime(new Date('2026-06-07T12:00:00Z').getTime())
      vi.advanceTimersByTime(2 * 60 * 1000)
      expect(raf).not.toHaveBeenCalled()
    })

    it('handles MaybeRefOrGetter inputs properly', () => {
      const baseTime = ref<number | null>(new Date('2026-06-07T12:00:00Z').getTime())
      const formatted = useRelativeTime(() => baseTime.value)

      expect(formatted.value).toBe('now')

      baseTime.value = null
      expect(formatted.value).toBeNull()
    })
  })
})

// Characterization of the local formatters these contracts replaced. Each column is the exact
// output one former copy produced at 2026-06-07T12:00:00Z, captured by running that copy verbatim
// before it was deleted, so the option each call site now passes is pinned to what it used to show:
//   seconds uptime   — WorkloadDetailPage and ContainerDetailPage fmtUptime
//   minutes uptime   — InstancesSection fmtUptime
//   card uptime      — ContainerCard formatUptime
//   seconds relative — NodeDetailPage formatRelative
describe('time format contracts reproduce the former local copies', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-06-07T12:00:00Z'))
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  const cases: Array<[string, string | null | undefined, string, string, string, string]> = [
    // label, input, seconds uptime, minutes uptime, card uptime, seconds relative
    ['null', null, '—', '—', '—', '—'],
    ['undefined', undefined, '—', '—', '—', '—'],
    ['empty', '', '—', '—', '—', '—'],
    ['now', '2026-06-07T12:00:00Z', '0s', '0m', '0m', 'now'],
    ['45 seconds', '2026-06-07T11:59:15Z', '45s', '0m', '0m', '45s ago'],
    ['90 seconds', '2026-06-07T11:58:30Z', '1m', '1m', '1m', '1m ago'],
    ['59m59s', '2026-06-07T11:00:01Z', '59m', '59m', '59m', '59m ago'],
    ['3 hours', '2026-06-07T09:00:00Z', '3h', '3h', '3h', '3h ago'],
    ['23h59m', '2026-06-06T12:01:00Z', '23h', '23h', '23h', '23h ago'],
    ['2 days', '2026-06-05T12:00:00Z', '2d', '2d', '2d', '2d ago'],
    ['30 seconds ahead', '2026-06-07T12:00:30Z', '—', '—', '-1m', '-30s ago'],
    ['2 hours ahead', '2026-06-07T14:00:00Z', '—', '—', '-120m', '-7200s ago'],
    ['unparseable', 'not-a-date', 'NaNd', 'NaNd', 'NaNm', 'NaNd ago'],
  ]

  it.each(cases)('%s', (_label, input, secondsUptime, minutesUptime, cardUptime, secondsRelative) => {
    expect(formatUptime(input, { seconds: true })).toBe(secondsUptime)
    expect(formatUptime(input)).toBe(minutesUptime)
    expect(formatUptime(input, { future: 'minutes' })).toBe(cardUptime)
    expect(formatRelative(input, Date.now(), { seconds: true })).toBe(secondsRelative)
  })

  // WorkloadDetailPage, ContainerDetailPage and RefreshHistoryTable fmtDate printed the locale date
  // and time; ResourcesPage fmtDate the locale date alone. Both rendered a missing value as a dash.
  it('formats absolute times the way the former fmtDate copies did', () => {
    const iso = '2026-06-07T11:58:30Z'
    expect(formatDateTime(iso)).toBe(inUiLocale(iso, datetimeFormats.en.dateTime))
    expect(formatDateTime('not-a-date')).toBe('Invalid Date')
    expect(formatDateTime(null)).toBe('—')
    expect(formatDateTime(undefined)).toBe('—')
    expect(formatDateTime('')).toBe('—')
  })

  // The default relative age, unchanged: under a minute, and ahead of the base time, is "now".
  it('keeps "now" for the default relative age', () => {
    expect(formatRelative('2026-06-07T11:59:15Z')).toBe('now')
    expect(formatRelative('2026-06-07T12:00:30Z')).toBe('now')
    expect(formatRelative('not-a-date')).toBe('NaNd ago')
    expect(formatRelative(null)).toBe('—')
  })
})

describe('formatUtcDate', () => {
  const originalTZ = process.env.TZ

  afterEach(() => {
    if (originalTZ === undefined) delete process.env.TZ
    else process.env.TZ = originalTZ
  })

  it('states the UTC calendar date', () => {
    expect(formatUtcDate('2026-04-02T09:30:00Z')).toBe('2026-04-02')
    expect(formatUtcDate(new Date('2026-04-02T00:00:00.000Z'))).toBe('2026-04-02')
  })

  it('renders a missing value as an em dash', () => {
    expect(formatUtcDate(null)).toBe('—')
    expect(formatUtcDate(undefined)).toBe('—')
    expect(formatUtcDate('')).toBe('—')
  })

  it('renders an unparseable value as Invalid Date without throwing', () => {
    expect(formatUtcDate('not a date')).toBe('Invalid Date')
  })

  // 23:30Z is already the next local day east of UTC and still the previous one far west of it:
  // the stated date must be the UTC one either way. The offsets prove TZ took effect.
  it.each([
    ['Etc/GMT+12', 720],
    ['Etc/GMT-12', -720],
    ['Pacific/Kiritimati', -840],
  ])('keeps 23:30Z on its UTC date under TZ=%s', (zone, offsetMinutes) => {
    process.env.TZ = zone
    expect(new Date('2026-04-02T23:30:00Z').getTimezoneOffset()).toBe(offsetMinutes)
    expect(formatUtcDate('2026-04-02T23:30:00Z')).toBe('2026-04-02')
    expect(formatUtcDate('2026-04-02T00:30:00Z')).toBe('2026-04-02')
  })
})

// QA-181: in Italian the ages stayed English ("now", "3m ago", "13s ago") beside a translated
// "tra 12 h".
describe('formatRelative in Italian', () => {
  afterEach(() => {
    i18n.global.locale.value = 'en'
  })

  it('words every age in the UI\'s language', () => {
    i18n.global.locale.value = 'it'
    const base = new Date('2026-06-07T12:00:00Z')

    expect(formatRelative('2026-06-07T12:00:00Z', base)).toBe('ora')
    expect(formatRelative('2026-06-07T11:59:47Z', base, { seconds: true })).toBe('13 s fa')
    expect(formatRelative('2026-06-07T11:57:00Z', base)).toBe('3 min fa')
    expect(formatRelative('2026-06-07T09:00:00Z', base)).toBe('3 h fa')
    expect(formatRelative('2026-06-04T12:00:00Z', base)).toBe('3 g fa')
    expect(formatRelative('2026-06-08T00:00:00Z', base)).toBe('tra 12 h')
  })
})

describe('formatLocalStamp', () => {
  const originalTZ = process.env.TZ

  afterEach(() => {
    if (originalTZ === undefined) delete process.env.TZ
    else process.env.TZ = originalTZ
  })

  // QA-136: a run started at 18:10 UTC read "18:10", unmarked, in a Tokyo browser.
  it('states the date and time to the minute in the viewer\'s timezone', () => {
    process.env.TZ = 'Asia/Tokyo'

    expect(formatLocalStamp('2026-11-05T18:10:57Z')).toBe('2026-11-06 03:10')
  })

  it('renders a missing value as an em dash and an unparseable one as Invalid Date', () => {
    expect(formatLocalStamp(null)).toBe('—')
    expect(formatLocalStamp('')).toBe('—')
    expect(formatLocalStamp('not a date')).toBe('Invalid Date')
  })
})

describe('formatUtcStamp', () => {
  const originalTZ = process.env.TZ

  afterEach(() => {
    if (originalTZ === undefined) delete process.env.TZ
    else process.env.TZ = originalTZ
  })

  it('states the UTC date and time to the minute', () => {
    expect(formatUtcStamp('2026-06-03T02:00:41Z')).toBe('2026-06-03 02:00')
  })

  // A schedule's next run is printed with its UTC marker, so a viewer far from UTC still reads UTC.
  it('keeps the UTC time whatever the timezone', () => {
    process.env.TZ = 'Etc/GMT-12'

    expect(new Date('2026-06-03T23:30:00Z').getTimezoneOffset()).toBe(-720)
    expect(formatUtcStamp('2026-06-03T23:30:00Z')).toBe('2026-06-03 23:30')
  })

  it('renders a missing value as an em dash and an unparseable one as Invalid Date', () => {
    expect(formatUtcStamp(null)).toBe('—')
    expect(formatUtcStamp('')).toBe('—')
    expect(formatUtcStamp('not a date')).toBe('Invalid Date')
  })
})
