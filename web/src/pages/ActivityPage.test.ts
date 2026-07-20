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

import { describe, it, expect, vi, beforeEach } from 'vitest'
import { reactive } from 'vue'
import { mount, flushPromises } from '@vue/test-utils'
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query'
import ActivityPage from './ActivityPage.vue'
import ActivityRow from '@/components/ActivityRow.vue'
import { makeTestI18n } from '@/test/i18n'
import type { AuditEvent } from '@/api/audit'

const routeMocks = vi.hoisted(() => ({ query: {} as Record<string, unknown> }))
const routerMocks = vi.hoisted(() => ({
  push: vi.fn(),
  replace: vi.fn((to: { query?: Record<string, unknown> }) => {
    for (const key of Object.keys(routeMocks.query)) delete routeMocks.query[key]
    Object.assign(routeMocks.query, to.query ?? {})
  }),
}))

// route.query must be reactive, like the real vue-router route object, so that
// router.replace() mutating it actually re-triggers ActivityPage's runIdFilter computed — a
// plain object would silently no-op that reactivity and mask the bug it's meant to catch. This
// must run after `reactive` is imported, so it can't live inside the vi.hoisted() call above.
routeMocks.query = reactive(routeMocks.query)

vi.mock('vue-router', () => ({
  useRoute: () => routeMocks,
  useRouter: () => routerMocks,
}))

let eventsFixture: AuditEvent[] = []
const listAuditEventsMock = vi.fn((params?: { runId?: string }) =>
  Promise.resolve({
    events: params?.runId ? eventsFixture.filter(e => e.runId === params.runId) : eventsFixture,
    meta: { total: eventsFixture.length, limit: 100, offset: 0 },
  }),
)

vi.mock('@/api/audit', () => ({
  auditKeys: { list: (params?: unknown) => ['audit', 'list', params ?? {}] },
  listAuditEvents: (params: { runId?: string }) => listAuditEventsMock(params),
}))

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

// Mutates the shared reactive query object in place rather than reassigning routeMocks.query,
// so later mutations (e.g. via routerMocks.replace) stay reactive to ActivityPage's computed.
function setRouteQuery(query: Record<string, unknown>) {
  for (const key of Object.keys(routeMocks.query)) delete routeMocks.query[key]
  Object.assign(routeMocks.query, query)
}

function mountPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return mount(ActivityPage, {
    global: {
      plugins: [makeTestI18n(), [VueQueryPlugin, { queryClient }]],
    },
  })
}

describe('ActivityPage', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    setRouteQuery({})
    eventsFixture = [event({ operationId: 'op-1' }), event({ operationId: 'op-2', actor: 'bob' })]
  })

  it('seeds the search box from ?q=', async () => {
    setRouteQuery({ q: 'bob' })
    const wrapper = mountPage()
    await flushPromises()

    const input = wrapper.find('input')
    expect((input.element as HTMLInputElement).value).toBe('bob')
    expect(wrapper.findAllComponents(ActivityRow)).toHaveLength(1)
  })

  it('?runId= filters server-side and shows a dismissible chip', async () => {
    setRouteQuery({ runId: 'run-12345678' })
    const wrapper = mountPage()
    await flushPromises()

    expect(listAuditEventsMock).toHaveBeenCalledWith(expect.objectContaining({ runId: 'run-12345678' }))
    const chip = wrapper.find('.filter-chip')
    expect(chip.text()).toContain('run-1234')
  })

  it('clicking the run-id chip clears the filter and re-queries without it', async () => {
    setRouteQuery({ runId: 'run-12345678' })
    const wrapper = mountPage()
    await flushPromises()
    listAuditEventsMock.mockClear()

    await wrapper.find('.filter-chip').trigger('click')
    await flushPromises()

    expect(routerMocks.replace).toHaveBeenCalledWith({ query: {} })
    expect(listAuditEventsMock).toHaveBeenCalledWith(expect.objectContaining({ runId: undefined }))
  })

  it('navigating from one ?runId= to another on the same page instance re-scopes the query', async () => {
    setRouteQuery({ runId: 'run-a' })
    const wrapper = mountPage()
    await flushPromises()
    expect(listAuditEventsMock).toHaveBeenCalledWith(expect.objectContaining({ runId: 'run-a' }))

    // Router reusing this component instance across two ?runId= deep links, not a remount.
    setRouteQuery({ runId: 'run-b' })
    await flushPromises()

    expect(listAuditEventsMock).toHaveBeenCalledWith(expect.objectContaining({ runId: 'run-b' }))
    expect(wrapper.find('.filter-chip').text()).toContain('run-b')
  })

  it('with no ?runId= in the URL, no chip renders and the query is unscoped', async () => {
    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.find('.filter-chip').exists()).toBe(false)
    expect(listAuditEventsMock).toHaveBeenCalledWith(expect.objectContaining({ runId: undefined }))
  })
})
