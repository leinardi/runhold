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


import { afterEach, describe, expect, it, vi } from 'vitest'
import Uptime from './Uptime.vue'
import { mountWithI18n } from '@/test/mount'

describe('Uptime', () => {
  afterEach(() => {
    vi.useRealTimers()
  })

  // QA-189: a new task read 5s for a minute and a half, and a Compose instance 0m; the age moves
  // while the page is open, counted in seconds for both.
  it('counts in seconds and keeps counting', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-11-29T10:00:05Z'))
    const wrapper = mountWithI18n(Uptime, { props: { startedAt: '2026-11-29T10:00:00Z' } })
    expect(wrapper.text()).toBe('5s')

    await vi.advanceTimersByTimeAsync(10_000)
    expect(wrapper.text()).toBe('15s')

    await vi.advanceTimersByTimeAsync(60_000)
    expect(wrapper.text()).toBe('1m')
    expect(wrapper.get('time').attributes('datetime')).toBe('2026-11-29T10:00:00Z')
  })

  it('reads a dash with no start', () => {
    expect(mountWithI18n(Uptime, { props: { startedAt: null } }).text()).toBe('—')
  })
})
