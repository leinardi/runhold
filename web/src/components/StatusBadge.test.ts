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

import { describe, expect, it } from 'vitest'
import StatusBadge from './StatusBadge.vue'
import { mountWithI18n } from '@/test/mount'

describe('StatusBadge', () => {
  // A finished job is an end state, not health: neutral, never the running badge's ok.
  it('draws complete neutral, apart from running', () => {
    const complete = mountWithI18n(StatusBadge, { props: { status: 'complete' } })
    const running = mountWithI18n(StatusBadge, { props: { status: 'running' } })

    expect(complete.text()).toBe('Complete')
    expect(complete.classes()).toContain('status--muted')
    expect(running.classes()).toContain('status--ok')
  })

  // Ended is not failed: a deliberate stop and a replaced task are neutral, like exited.
  it.each([
    ['stopped', 'Stopped'],
    ['replaced', 'Replaced'],
  ] as const)('draws %s neutral with its label', (status, label) => {
    const badge = mountWithI18n(StatusBadge, { props: { status } })

    expect(badge.text()).toBe(label)
    expect(badge.classes()).toContain('status--muted')
  })
})
