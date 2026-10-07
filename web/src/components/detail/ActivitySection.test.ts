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
import type { AuditEvent } from '@/api/audit'
import ActivitySection from './ActivitySection.vue'
import { mountWithI18n } from '@/test/mount'

const restart = {
  operationId: 'op-1',
  trigger: 'manual',
  actor: 'roberto',
  targetType: 'service',
  targetId: 'svc-1',
  action: 'service.restart',
  result: 'success',
  startedAt: new Date(Date.now() - 14 * 60_000).toISOString(),
  errorDetails: 'rolling restart',
} as unknown as AuditEvent

describe('ActivitySection', () => {
  it('leads with the last action and lists what each event did, not who ran it', () => {
    const wrapper = mountWithI18n(ActivitySection, { props: { title: 'Recent activity', events: [restart], emptyText: 'none' } })

    expect(wrapper.find('.la-v').text()).toBe('service.restart · 14m ago')
    expect(wrapper.find('.am-detail').text()).not.toBe('roberto')
  })

  it('says no action is recorded when there is none', () => {
    const wrapper = mountWithI18n(ActivitySection, { props: { title: 'Recent activity', events: [], emptyText: 'none' } })

    expect(wrapper.find('.la-v').text()).toBe('No Runhold actions recorded.')
  })
})
