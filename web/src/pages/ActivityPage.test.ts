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
import { reactive } from 'vue'
import { mount, flushPromises } from '@vue/test-utils'
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query'
import ActivityPage from './ActivityPage.vue'
import ActivityRow from '@/components/ActivityRow.vue'
import FacetChip from '@/components/FacetChip.vue'
import { makeTestI18n } from '@/test/i18n'
import { COMPACT_QUERY } from '@/composables/useMediaQuery'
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

// A facet's menu is rendered into a portal by the shared FacetChip, which has its own test for
// opening, keyboard handling and dismissal. What matters here is the page's half of the contract:
// choosing a value re-queries the server with it.
function facetChip(wrapper: ReturnType<typeof mount>, label: string) {
  return wrapper.findAllComponents(FacetChip)
    .find((chip) => (chip.props() as { label: string }).label === label)!
}

function selectFacet(wrapper: ReturnType<typeof mount>, label: string, value: string) {
  facetChip(wrapper, label).vm.$emit('update:modelValue', value)
}

function facetOptions(wrapper: ReturnType<typeof mount>, label: string): string[] {
  const { options } = facetChip(wrapper, label).props() as { options: readonly { value: string }[] }

  return options.map((option) => option.value)
}

function lastParams(): Record<string, unknown> {
  return listAuditEventsMock.mock.calls.at(-1)![0] as Record<string, unknown>
}

function mountPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return mount(ActivityPage, {
    attachTo: document.body,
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

// viewports.md: the audit log's facets collapse into a bottom sheet on a phone, behind a button
// that counts what is set — the same contract as Workloads.
describe('ActivityPage filter sheet', () => {
  function setViewport(compact: boolean) {
    vi.stubGlobal('matchMedia', (query: string) => ({
      matches: compact && query === COMPACT_QUERY,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    }))
  }

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  // The button is always there, because the facets always are. What it counts is what is set —
  // "Filters" alone would leave an operator with a short list and no idea why.
  it('counts nothing when no facet is set', async () => {
    setViewport(true)
    setRouteQuery({})

    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.get('.filtersheet__trigger').text()).not.toContain('(')

    wrapper.unmount()
  })

  it('counts the run the page was reached from, and clears it from inside the sheet', async () => {
    setViewport(true)
    setRouteQuery({ runId: 'run-4f2a1234' })

    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.get('.filtersheet__trigger').text()).toContain('Filters (1)')

    await wrapper.get('.filtersheet__trigger').trigger('click')
    await flushPromises()

    const chip = [...document.querySelectorAll<HTMLElement>('.filtersheet__body .filter-chip')]
      .find((candidate) => candidate.textContent?.includes('run-4f2a'))
    expect(chip).toBeDefined()

    chip!.click()
    await flushPromises()

    expect(routeMocks.query.runId).toBeUndefined()
    expect(wrapper.get('.filtersheet__trigger').text()).not.toContain('(')

    wrapper.unmount()
  })

  it('counts each facet the sheet holds', async () => {
    setViewport(true)
    setRouteQuery({})

    const wrapper = mountPage()
    await flushPromises()

    // The facets live inside the sheet, so they exist only once it is open on a phone.
    await wrapper.get('.filtersheet__trigger').trigger('click')
    await flushPromises()

    selectFacet(wrapper, 'Resource', 'container')
    await flushPromises()
    expect(wrapper.get('.filtersheet__trigger').text()).toContain('Filters (1)')

    selectFacet(wrapper, 'Result', 'failure')
    await flushPromises()
    expect(wrapper.get('.filtersheet__trigger').text()).toContain('Filters (2)')

    wrapper.unmount()
  })
})

// Every facet narrows server-side: the log is unbounded and paginated, so filtering the loaded page
// would answer about the page rather than about the log.
describe('ActivityPage facets', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    setRouteQuery({})
    eventsFixture = [event({ operationId: 'op-1' }), event({ operationId: 'op-2', actor: 'bob' })]
  })

  it.each([
    ['Resource', 'container', 'targetType'],
    ['Node', 'node-a', 'nodeId'],
    ['Result', 'failure', 'result'],
    ['Trigger', 'schedule', 'trigger'],
  ])('re-queries with the %s facet', async (label, value, param) => {
    const wrapper = mountPage()
    await flushPromises()
    listAuditEventsMock.mockClear()

    selectFacet(wrapper, label, value)
    await flushPromises()

    expect(listAuditEventsMock).toHaveBeenCalledWith(expect.objectContaining({ [param]: value }))

    wrapper.unmount()
  })

  it('offers the action names the loaded page contains, and filters on the chosen one', async () => {
    eventsFixture = [
      event({ operationId: 'op-1', action: 'service.restart' }),
      event({ operationId: 'op-2', action: 'image.digest.refresh' }),
    ]

    const wrapper = mountPage()
    await flushPromises()

    const options = facetOptions(wrapper, 'Action type')
    expect(options).toEqual(['image.digest.refresh', 'service.restart'])

    listAuditEventsMock.mockClear()
    selectFacet(wrapper, 'Action type', 'service.restart')
    await flushPromises()

    expect(listAuditEventsMock).toHaveBeenCalledWith(
      expect.objectContaining({ action: 'service.restart' }),
    )

    wrapper.unmount()
  })

  // The cutoff is captured once, not recomputed per render: a `since` that slid with the clock
  // would change the query key on every tick and refetch forever.
  it('turns a time range into a fixed since, and drops it when set back to any time', async () => {
    const wrapper = mountPage()
    await flushPromises()

    selectFacet(wrapper, 'Time range', '24h')
    await flushPromises()

    const since = lastParams().since as string
    expect(Date.parse(since)).toBeLessThanOrEqual(Date.now() - 23 * 60 * 60 * 1000)

    await flushPromises()
    expect(lastParams().since).toBe(since)

    selectFacet(wrapper, 'Time range', '')
    await flushPromises()

    expect(lastParams().since).toBeUndefined()

    wrapper.unmount()
  })

  it('clears every facet at once', async () => {
    const wrapper = mountPage()
    await flushPromises()

    selectFacet(wrapper, 'Resource', 'container')
    selectFacet(wrapper, 'Trigger', 'schedule')
    await flushPromises()

    await wrapper.get('.fb-clear').trigger('click')
    await flushPromises()

    expect(lastParams().targetType).toBeUndefined()
    expect(lastParams().trigger).toBeUndefined()

    wrapper.unmount()
  })
})
