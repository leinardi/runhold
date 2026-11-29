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
  afterEach(() => {
    vi.useRealTimers()
  })

  // QA-189: Last action's age moves while the page is open.
  it("keeps Last action's age current", async () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-11-29T10:14:00Z'))
    const event = { ...restart, startedAt: '2026-11-29T10:00:00Z' } as AuditEvent
    const wrapper = mountWithI18n(ActivitySection, { props: { title: 'Recent activity', events: [event], emptyText: 'none' } })
    expect(wrapper.find('.la-v').text()).toContain('14m ago')

    await vi.advanceTimersByTimeAsync(60_000)

    expect(wrapper.find('.la-v').text()).toContain('15m ago')
  })

  it('leads with the last action and lists what each event did, not who ran it', () => {
    const wrapper = mountWithI18n(ActivitySection, { props: { title: 'Recent activity', events: [restart], emptyText: 'none' } })

    expect(wrapper.find('.la-v').text()).toBe('rolling restart · Succeeded · 14m ago')
    expect(wrapper.find('.am-detail').text()).not.toBe('roberto')
  })

  // QA-100: the rows and Last action read the outcome in Activity's words, not the audit key, and
  // Last action carries the result.
  it('reads an event by its outcome phrase and Last action by its result, not by audit key', () => {
    const refresh = {
      ...restart, operationId: 'op-2', action: 'compose.image_digest_refresh', result: 'failure', errorDetails: undefined,
      outcome: { kind: 'error', error: { code: 'timeout' } },
    } as unknown as AuditEvent
    const wrapper = mountWithI18n(ActivitySection, { props: { title: 'Recent activity', events: [refresh, restart], emptyText: 'none' } })

    expect(wrapper.text()).not.toContain('compose.image_digest_refresh')
    expect(wrapper.text()).not.toContain('service.restart')
    expect(wrapper.find('.la-v').text()).toContain('Failed')
    expect(wrapper.findAll('.am-detail')[1]!.text()).toBe('rolling restart')
  })

  it('falls back to the action name when an event has no phrase and no error', () => {
    const bare = { ...restart, errorDetails: undefined } as unknown as AuditEvent
    const wrapper = mountWithI18n(ActivitySection, { props: { title: 'Recent activity', events: [bare], emptyText: 'none' } })

    expect(wrapper.find('.am-detail').text()).toBe('service.restart')
  })

  it('says no action is recorded when there is none', () => {
    const wrapper = mountWithI18n(ActivitySection, { props: { title: 'Recent activity', events: [], emptyText: 'none' } })

    expect(wrapper.find('.la-v').text()).toBe('No Runhold actions recorded.')
  })
})
