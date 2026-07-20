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

  it('a job event without a runId falls back to /activity', () => {
    const wrapper = mountRow({
      event: event({ targetType: 'job', targetId: 'digest-refresh', action: 'job.skip' }),
    })

    const link = wrapper.find('.act-jump')
    expect(link.attributes('href')).toBe('/activity')
    expect(link.attributes('title')).toBe('View in activity')
  })

  it('a non-job event always jumps to /activity, even if runId were somehow set', () => {
    const wrapper = mountRow({ event: event({ targetType: 'service', runId: 'run-1' }) })

    const link = wrapper.find('.act-jump')
    expect(link.attributes('href')).toBe('/activity')
  })

  it('a compact row renders no jump link', () => {
    const wrapper = mountRow({ event: event(), compact: true })

    expect(wrapper.find('.act-jump').exists()).toBe(false)
  })
})
