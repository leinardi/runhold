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
import type { Router } from 'vue-router'
import { flushPromises, type VueWrapper } from '@vue/test-utils'
import ActivityPage from './ActivityPage.vue'
import ActivityRow from '@/components/ActivityRow.vue'
import FacetChip from '@/components/FacetChip.vue'
import SortChip from '@/components/SortChip.vue'
import { mountWithQuery } from '@/test/mountQuery'
import { routerAt, urlOf } from '@/test/router'
import { stubViewport } from '@/test/viewport'
import type { AuditEvent, AuditFacets } from '@/api/audit'

let eventsFixture: AuditEvent[] = []
let facetsFixture: AuditFacets | undefined
const listAuditEventsMock = vi.fn((params?: { runId?: string }) =>
  Promise.resolve({
    events: params?.runId ? eventsFixture.filter(e => e.runId === params.runId) : eventsFixture,
    meta: { total: eventsFixture.length, limit: 100, offset: 0 },
    facets: facetsFixture,
  }),
)

vi.mock('@/api/audit', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/audit')>()),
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

// The URL the next mountPage opens the page on, and the router it opened it with.
let startUrl = '/activity'
let router: Router

beforeEach(() => {
  startUrl = '/activity'
})

function setRouteQuery(query: Record<string, string>) {
  const search = new URLSearchParams(query).toString()
  startUrl = search ? `/activity?${search}` : '/activity'
}

// A facet's menu is rendered into a portal by the shared FacetChip, which has its own test for
// opening, keyboard handling and dismissal. What matters here is the page's half of the contract:
// choosing a value re-queries the server with it.
function facetChip(wrapper: VueWrapper, label: string) {
  return wrapper.findAllComponents(FacetChip)
    .find((chip) => (chip.props() as { label: string }).label === label)!
}

function selectFacet(wrapper: VueWrapper, label: string, value: string) {
  facetChip(wrapper, label).vm.$emit('update:modelValue', value)
}

function lastParams(): Record<string, unknown> {
  return listAuditEventsMock.mock.calls.at(-1)![0] as Record<string, unknown>
}

async function mountPage() {
  router = await routerAt(startUrl)

  return mountWithQuery(ActivityPage, { attach: true, plugins: [router] })
}

describe('ActivityPage', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    setRouteQuery({})
    eventsFixture = [event({ operationId: 'op-1' }), event({ operationId: 'op-2', actor: 'bob' })]
    facetsFixture = undefined
  })

  // A search from the URL is in the very first request: the unsearched log is never fetched first.
  it('seeds the search box from ?q= and sends it with the first request', async () => {
    setRouteQuery({ q: ' bob ' })
    const wrapper = await mountPage()
    await flushPromises()

    const input = wrapper.find('input')
    expect((input.element as HTMLInputElement).value).toBe(' bob ')
    expect(listAuditEventsMock).toHaveBeenCalledTimes(1)
    expect(lastParams()).toMatchObject({ q: 'bob', facets: true, offset: 0 })
  })

  // The server searches every event, so the page shows what it answered rather than narrowing the
  // loaded page again: the tally's X and Y both come from that answer.
  it('shows the server\'s matches as they are, and tallies them', async () => {
    setRouteQuery({ q: 'a container id' })
    const wrapper = await mountPage()
    await flushPromises()

    expect(wrapper.findAllComponents(ActivityRow)).toHaveLength(2)
    expect(wrapper.text()).toContain('2 of 2')
  })

  // The server refuses a search over 200 characters, and a refusal would read as "nothing matches".
  // The box stops a paste at the cap, and a longer search from a URL is cut before it is sent.
  it('never sends a search longer than the server accepts', async () => {
    setRouteQuery({ q: 'é'.repeat(201) })
    const wrapper = await mountPage()
    await flushPromises()

    expect(wrapper.get('input').attributes('maxlength')).toBe('200')
    expect(lastParams().q).toBe('é'.repeat(200))
  })

  // One request per word, not per keystroke; emptying the box is not typing, and applies at once.
  it('sends the search once typing pauses, and clears it at once', async () => {
    const wrapper = await mountPage()
    await flushPromises()
    const input = wrapper.get('input')

    await input.setValue('3f')
    await input.setValue('3f9c')
    await new Promise((resolve) => setTimeout(resolve, 300))
    await flushPromises()

    const searches = listAuditEventsMock.mock.calls.map((call) => (call[0] as { q?: string }).q)
    expect(searches).toEqual([undefined, '3f9c'])

    await input.setValue('')
    await flushPromises()

    expect(lastParams().q).toBeUndefined()
  })

  it('?runId= filters server-side and shows a dismissible chip', async () => {
    setRouteQuery({ runId: 'run-12345678' })
    const wrapper = await mountPage()
    await flushPromises()

    expect(listAuditEventsMock).toHaveBeenCalledWith(expect.objectContaining({ runId: 'run-12345678' }))
    const chip = wrapper.find('.filter-chip')
    expect(chip.text()).toContain('run-1234')
  })

  it('clicking the run-id chip clears the filter and re-queries without it', async () => {
    setRouteQuery({ runId: 'run-12345678' })
    const wrapper = await mountPage()
    await flushPromises()
    listAuditEventsMock.mockClear()

    await wrapper.find('.filter-chip').trigger('click')
    await flushPromises()

    expect(urlOf(router)).toBe('/activity')
    expect(listAuditEventsMock).toHaveBeenCalledWith(expect.objectContaining({ runId: undefined }))
  })

  it('navigating from one ?runId= to another on the same page instance re-scopes the query', async () => {
    setRouteQuery({ runId: 'run-a' })
    const wrapper = await mountPage()
    await flushPromises()
    expect(listAuditEventsMock).toHaveBeenCalledWith(expect.objectContaining({ runId: 'run-a' }))

    // Router reusing this component instance across two ?runId= deep links, not a remount.
    await router.push('/activity?runId=run-b')
    await flushPromises()

    expect(listAuditEventsMock).toHaveBeenCalledWith(expect.objectContaining({ runId: 'run-b' }))
    expect(wrapper.find('.filter-chip').text()).toContain('run-b')
  })

  it('with no ?runId= in the URL, no chip renders and the query is unscoped', async () => {
    const wrapper = await mountPage()
    await flushPromises()

    expect(wrapper.find('.filter-chip').exists()).toBe(false)
    expect(listAuditEventsMock).toHaveBeenCalledWith(expect.objectContaining({ runId: undefined }))
  })
})

// viewports.md: the audit log's facets collapse into a bottom sheet on a phone, behind a button
// that counts what is set — the same contract as Workloads.
describe('ActivityPage filter sheet', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  // The button is always there, because the facets always are. What it counts is what is set —
  // "Filters" alone would leave an operator with a short list and no idea why.
  it('counts nothing when no facet is set', async () => {
    stubViewport(true)
    setRouteQuery({})

    const wrapper = await mountPage()
    await flushPromises()

    expect(wrapper.get('.filtersheet__trigger').text()).not.toContain('(')
  })

  it('counts the run the page was reached from, and clears it from inside the sheet', async () => {
    stubViewport(true)
    setRouteQuery({ runId: 'run-4f2a1234' })

    const wrapper = await mountPage()
    await flushPromises()

    expect(wrapper.get('.filtersheet__trigger').text()).toContain('Filters (1)')

    await wrapper.get('.filtersheet__trigger').trigger('click')
    await flushPromises()

    const chip = [...document.querySelectorAll<HTMLElement>('.filtersheet__body .filter-chip')]
      .find((candidate) => candidate.textContent?.includes('run-4f2a'))
    expect(chip).toBeDefined()

    chip!.click()
    await flushPromises()

    expect(urlOf(router)).toBe('/activity')
    expect(wrapper.get('.filtersheet__trigger').text()).not.toContain('(')
  })

  it('counts each facet the sheet holds', async () => {
    stubViewport(true)
    setRouteQuery({})

    const wrapper = await mountPage()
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
  })
})

// Every facet narrows server-side: the log is unbounded and paginated, so filtering the loaded page
// would answer about the page rather than about the log.
describe('ActivityPage facets', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    setRouteQuery({})
    eventsFixture = [event({ operationId: 'op-1' }), event({ operationId: 'op-2', actor: 'bob' })]
    facetsFixture = undefined
  })

  it.each([
    ['Resource', 'container', 'targetType'],
    ['Node', 'node-a', 'nodeId'],
    ['Result', 'failure', 'result'],
    ['Trigger', 'schedule', 'trigger'],
  ])('re-queries with the %s facet', async (label, value, param) => {
    const wrapper = await mountPage()
    await flushPromises()
    listAuditEventsMock.mockClear()

    selectFacet(wrapper, label, value)
    await flushPromises()

    expect(listAuditEventsMock).toHaveBeenCalledWith(expect.objectContaining({ [param]: value }))
  })

  // The page holds one page of an unbounded log, so the menus come from the server's counts over
  // the whole matching set rather than from the loaded rows.
  it('asks for facet counts and offers the values the server counted', async () => {
    facetsFixture = {
      targetTypes: [],
      nodes: [],
      actions: [
        { value: 'image.digest.refresh', count: 4 },
        { value: 'service.restart', count: 9 },
      ],
      results: [],
      triggers: [],
    }

    const wrapper = await mountPage()
    await flushPromises()

    expect(lastParams().facets).toBe(true)

    const { options } = facetChip(wrapper, 'Action type').props() as {
      options: readonly { value: string; count?: number }[]
    }
    expect(options.map((option) => [option.value, option.count])).toEqual([
      ['image.digest.refresh', 4],
      ['service.restart', 9],
    ])

    listAuditEventsMock.mockClear()
    selectFacet(wrapper, 'Action type', 'service.restart')
    await flushPromises()

    expect(listAuditEventsMock).toHaveBeenCalledWith(
      expect.objectContaining({ action: 'service.restart' }),
    )
  })

  // The cutoff is captured once, not recomputed per render: a `since` that slid with the clock
  // would change the query key on every tick and refetch forever.
  it('turns a time range into a fixed since, and drops it when set back to any time', async () => {
    const wrapper = await mountPage()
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
  })

  it('clears every facet at once', async () => {
    const wrapper = await mountPage()
    await flushPromises()

    selectFacet(wrapper, 'Resource', 'container')
    selectFacet(wrapper, 'Trigger', 'schedule')
    await flushPromises()

    await wrapper.get('.fb-clear').trigger('click')
    await flushPromises()

    expect(lastParams().targetType).toBeUndefined()
    expect(lastParams().trigger).toBeUndefined()
  })
})

// The log pages by offset, 20 at a time. A growing limit would stop at the 500 the server clamps
// it to while still offering the button — the silent truncation this paging exists to prevent.
describe('ActivityPage paging and order', () => {
  function pagedLog(count: number) {
    const log = Array.from({ length: count }, (_, i) => event({ operationId: `op-${i}` }))
    listAuditEventsMock.mockImplementation(((params: { limit?: number; offset?: number; order?: string }) => {
      const ordered = params.order === 'asc' ? [...log].reverse() : log
      const offset = params.offset ?? 0

      return Promise.resolve({
        events: ordered.slice(offset, offset + (params.limit ?? 20)),
        meta: { total: log.length, limit: params.limit ?? 20, offset },
        facets: undefined,
      })
    }) as never)
  }

  function loadButton(wrapper: VueWrapper) {
    return wrapper.findAll('.pager button').find((b) => /Load (older|newer)/.test(b.text()))
  }

  beforeEach(() => {
    vi.clearAllMocks()
    setRouteQuery({})
  })

  afterEach(() => {
    listAuditEventsMock.mockReset()
  })

  it('pages the log to the end, one offset at a time', async () => {
    pagedLog(101)
    const wrapper = await mountPage()
    await flushPromises()

    expect(lastParams()).toMatchObject({ limit: 20, order: 'desc' })
    expect(wrapper.get('.pager .pg-range').text()).toBe('1–20 of 101')

    for (let page = 1; page <= 5; page++) {
      await loadButton(wrapper)!.trigger('click')
      await flushPromises()
      expect(lastParams()).toMatchObject({ offset: page * 20, limit: 20 })
    }

    expect(wrapper.findAllComponents(ActivityRow)).toHaveLength(101)
    expect(loadButton(wrapper)).toBeUndefined()
    expect(wrapper.get('.pager .pg-range').text()).toBe('1–101 of 101')
    expect(wrapper.get('.pager .pg-end').text()).toContain('Beginning of log · first entry ')
  })

  it('shows the end state at once when exactly one page matches', async () => {
    pagedLog(20)
    const wrapper = await mountPage()
    await flushPromises()

    expect(wrapper.findAllComponents(ActivityRow)).toHaveLength(20)
    expect(loadButton(wrapper)).toBeUndefined()
    expect(wrapper.get('.pager').text()).toContain('Beginning of log')
  })

  it('reads oldest first as asc, and extends the log newer-wards', async () => {
    pagedLog(30)
    const wrapper = await mountPage()
    await flushPromises()

    wrapper.getComponent(SortChip).vm.$emit('update:modelValue', 'oldest')
    await flushPromises()

    expect(lastParams()).toMatchObject({ order: 'asc', offset: 0 })
    expect(loadButton(wrapper)!.text()).toBe('Load newer')
    expect(wrapper.find('.fb-clear').exists()).toBe(false)

    await loadButton(wrapper)!.trigger('click')
    await flushPromises()

    expect(wrapper.get('.pager .pg-end').text()).toContain('End of log · latest entry ')
  })

  it('starts again from the first page when a facet changes', async () => {
    pagedLog(50)
    const wrapper = await mountPage()
    await flushPromises()

    await loadButton(wrapper)!.trigger('click')
    await flushPromises()
    expect(lastParams().offset).toBe(20)

    selectFacet(wrapper, 'Resource', 'container')
    await flushPromises()

    expect(lastParams()).toMatchObject({ targetType: 'container', offset: 0 })
    expect(wrapper.findAllComponents(ActivityRow)).toHaveLength(20)
  })
})

// An empty log is only "filtered to nothing" when something narrows it. With no filter set there is
// nothing to clear, so the Clear filters CTA would be a button that does nothing.
describe('ActivityPage empty state', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    setRouteQuery({})
    eventsFixture = []
    facetsFixture = undefined
  })

  it('says there is no activity yet, with no Clear filters, when nothing is filtered', async () => {
    const wrapper = await mountPage()
    await flushPromises()

    const empty = wrapper.get('.empty-state')
    expect(empty.text()).toContain('No activity yet.')
    expect(empty.find('button').exists()).toBe(false)
  })

  // The search matches on the trimmed query, so whitespace alone narrows nothing.
  it('treats a whitespace-only search as no filter', async () => {
    setRouteQuery({ q: '   ' })
    const wrapper = await mountPage()
    await flushPromises()

    const empty = wrapper.get('.empty-state')
    expect(empty.text()).toContain('No activity yet.')
    expect(empty.find('button').exists()).toBe(false)
  })

  it('offers Clear filters once a filter narrows the log to nothing', async () => {
    setRouteQuery({ q: 'bob' })
    const wrapper = await mountPage()
    await flushPromises()

    const empty = wrapper.get('.empty-state')
    expect(empty.text()).toContain('No activity matches these filters.')
    expect(empty.get('button').text()).toBe('Clear filters')
  })
})

// Search, facets, the run scope and the order live in the URL (navigation.md), so Back, reload and
// a shared link restore the view.
describe('ActivityPage URL state', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    eventsFixture = [event({ operationId: 'op-1' })]
    facetsFixture = undefined
  })

  it('restores every facet and the order from the URL, the time range included', async () => {
    setRouteQuery({
      targetType: 'container',
      node: 'node-a',
      action: 'container.restart',
      result: 'failure',
      trigger: 'schedule',
      range: '24h',
      order: 'oldest',
    })
    await mountPage()
    await flushPromises()

    // The first request already carries the cutoff: a restored range is not applied a fetch late.
    const first = listAuditEventsMock.mock.calls[0]![0] as Record<string, unknown>
    expect(first).toMatchObject({
      targetType: 'container',
      nodeId: 'node-a',
      action: 'container.restart',
      result: 'failure',
      trigger: 'schedule',
      order: 'asc',
    })
    expect(Date.parse(first.since as string)).toBeLessThanOrEqual(Date.now() - 23 * 60 * 60 * 1000)
  })

  it('drops a value outside a closed vocabulary', async () => {
    setRouteQuery({ result: 'sideways', range: '3w', order: 'sideways' })
    await mountPage()
    await flushPromises()

    expect(lastParams()).toMatchObject({ result: undefined, since: undefined, order: 'desc' })
    expect(urlOf(router)).toBe('/activity')
  })

  it('writes a chosen facet and the order back to the URL', async () => {
    const wrapper = await mountPage()
    await flushPromises()

    selectFacet(wrapper, 'Result', 'failure')
    wrapper.getComponent(SortChip).vm.$emit('update:modelValue', 'oldest')
    await flushPromises()

    expect(urlOf(router)).toBe('/activity?order=oldest&result=failure')
  })

  // A run's "View in activity" toast names the run even when the page is already open on it with the
  // scope cleared: the link re-scopes the page rather than being dropped as a duplicate.
  it('re-scopes to the run a link names, even after the scope was cleared', async () => {
    setRouteQuery({ runId: 'run-12345678' })
    const wrapper = await mountPage()
    await flushPromises()

    await wrapper.find('.filter-chip').trigger('click')
    await flushPromises()
    expect(urlOf(router)).toBe('/activity')

    await router.push('/activity?runId=run-12345678')
    await flushPromises()

    expect(lastParams().runId).toBe('run-12345678')
    expect(urlOf(router)).toBe('/activity?runId=run-12345678')
  })
})
