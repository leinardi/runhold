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

import { describe, it, expect } from 'vitest'
import { defineComponent, h } from 'vue'
import { mount } from '@vue/test-utils'
import ActivityRow from './ActivityRow.vue'
import { makeTestI18n } from '@/test/i18n'
import type { AuditEvent } from '@/api/audit'

function toHref(to: string | { path: string; query?: Record<string, string> }): string {
  if (typeof to === 'string') return to
  const qs = Object.entries(to.query ?? {}).map(([k, v]) => `${k}=${v}`).join('&')
  return qs ? `${to.path}?${qs}` : to.path
}

const RouterLinkStub = defineComponent({
  props: { to: { type: [String, Object], required: true } },
  setup(props, { slots }) {
    return () => h('a', { href: toHref(props.to as never) }, slots.default?.())
  },
})

function event(overrides: Partial<AuditEvent> = {}): AuditEvent {
  return {
    operationId: 'op-1',
    trigger: 'manual',
    actor: 'roberto',
    targetType: 'service',
    targetId: 'svc-1',
    targetName: 'traefik',
    action: 'service.restart',
    result: 'success',
    startedAt: '2026-07-04T04:00:00Z',
    ...overrides,
  } as AuditEvent
}

function mountRow(props: { event: AuditEvent; compact?: boolean }) {
  return mount(ActivityRow, {
    props,
    global: {
      stubs: { RouterLink: RouterLinkStub },
      plugins: [makeTestI18n()],
    },
  })
}

describe('ActivityRow', () => {
  it('a job event with a runId jumps to the job\'s run report, scoped by runId', () => {
    const wrapper = mountRow({
      event: event({ targetType: 'job', targetId: 'digest-refresh', runId: 'run-1', action: 'job.run' }),
    })

    const link = wrapper.find('.act-jump')
    expect(link.attributes('href')).toBe('/maintenance/digest-refresh?runId=run-1')
    expect(link.attributes('title')).toBe('View run report')
  })

  // The jump opens the row's subject. A subject with no page of its own gets no link at all: an
  // arrow that lands back on the list the row is already in is a dead affordance.
  it.each([
    ['a service', { targetType: 'service', targetId: 'svc-1', targetName: 'traefik' }, '/workloads/svc-1', 'Open workload traefik'],
    ['a Compose service', { targetType: 'compose_service', targetId: 'cmp_abc', targetName: 'media/web' }, '/workloads/cmp_abc', 'Open workload media/web'],
    ['a container', { targetType: 'container', targetId: 'ctr-9', targetName: 'api-1' }, '/containers/ctr-9', 'Open container api-1'],
    ['a node', { targetType: 'node', targetId: 'node-a', targetName: 'castor' }, '/nodes/node-a', 'Open node castor'],
  ])('%s event opens its own page', (_label, overrides, href, title) => {
    const wrapper = mountRow({ event: event(overrides as Partial<AuditEvent>) })

    const link = wrapper.find('.act-jump')
    expect(link.attributes('href')).toBe(href)
    expect(link.attributes('title')).toBe(title)
  })

  it('names the subject by id when it has no name', () => {
    const wrapper = mountRow({ event: event({ targetName: null, targetId: 'svc-1' }) })

    expect(wrapper.get('.act-jump').attributes('title')).toBe('Open workload svc-1')
  })

  it.each([
    ['a job with no run', { targetType: 'job', targetId: 'digest-refresh', action: 'job.skip' }],
    ['an agent token', { targetType: 'agent_token', targetId: 'tok-1' }],
    ['an agent', { targetType: 'agent', targetId: 'agent-1' }],
  ])('%s gets no jump link', (_label, overrides) => {
    const wrapper = mountRow({ event: event(overrides as Partial<AuditEvent>) })

    expect(wrapper.find('.act-jump').exists()).toBe(false)
  })

  it('a compact row renders no jump link', () => {
    const wrapper = mountRow({ event: event(), compact: true })

    expect(wrapper.find('.act-jump').exists()).toBe(false)
  })
})
