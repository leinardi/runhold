import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { ref } from 'vue'
import { useRelativeTime, useDateTime, formatDateTime, formatRelative } from './useTimeFormat'

describe('useTimeFormat utility and composables', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-06-07T12:00:00Z'))
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  describe('formatDateTime', () => {
    it('formats a date correctly', () => {
      const date = new Date('2026-06-07T12:00:00Z')
      expect(formatDateTime(date)).toContain('2026')
    })
  })

  describe('formatRelative', () => {
    it('returns "just now" for current time', () => {
      const now = new Date('2026-06-07T12:00:00Z').getTime()
      expect(formatRelative(now, now)).toBe('just now')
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

      expect(formatted.value).toBe('just now')

      // Fast-forward 1 minute
      vi.advanceTimersByTime(60 * 1000)
      expect(formatted.value).toBe('1m ago')

      // Fast-forward 59 minutes
      vi.advanceTimersByTime(59 * 60 * 1000)
      expect(formatted.value).toBe('1h ago')
    })

    it('handles MaybeRefOrGetter inputs properly', () => {
      const baseTime = ref<number | null>(new Date('2026-06-07T12:00:00Z').getTime())
      const formatted = useRelativeTime(() => baseTime.value)

      expect(formatted.value).toBe('just now')

      baseTime.value = null
      expect(formatted.value).toBeNull()
    })
  })
})
