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
import { mount, flushPromises } from '@vue/test-utils'
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query'
import WorkloadsPage from './WorkloadsPage.vue'
import WorkloadCard from '@/components/WorkloadCard.vue'
import { makeTestI18n } from '@/test/i18n'
import type { ListWorkloadsParams, Workload } from '@/api/workloads'

const routeMocks = vi.hoisted(() => ({ query: {} as Record<string, string> }))

vi.mock('vue-router', () => ({
  useRoute: () => ({ query: routeMocks.query }),
}))

const response = vi.hoisted(() => ({
  items: [] as Workload[],
  total: 0,
  projects: [] as string[],
  counts: { all: 0, needsAttention: 0, updatesAvailable: 0, releasesAvailable: 0 },
}))

const listWorkloads = vi.hoisted(() => vi.fn())

vi.mock('@/api/workloads', () => ({
  workloadKeys: {
    all: ['workloads'],
    list: (params?: unknown) => ['workloads', 'list', params ?? {}],
    detail: (id: string) => ['workloads', 'detail', id],
  },
  listWorkloads,
}))

function workload(overrides: Partial<Workload> = {}): Workload {
  return {
    id: 'svc-1',
    type: 'swarm',
    name: 'api',
    project: null,
    status: 'running',
    imageRef: 'registry.example/api:latest',
    imageState: 'uniform',
    flags: [],
    nodes: [],
    agentIds: [],
    stale: false,
    protected: false,
    ...overrides,
  }
}

function mountPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })

  return mount(WorkloadsPage, {
    global: {
      // FilterChip stays real: the chips are the page's whole filtering surface, and a stub would
      // let a chip that never re-queries pass.
      stubs: {
        WorkloadCard: true,
        SkeletonCard: true,
        EmptyState: true,
        SearchInput: true,
      },
      plugins: [makeTestI18n(), [VueQueryPlugin, { queryClient }]],
    },
  })
}

function lastParams(): ListWorkloadsParams {
  return listWorkloads.mock.calls.at(-1)![0] as ListWorkloadsParams
}

function chipByText(wrapper: ReturnType<typeof mount>, text: string) {
  return wrapper.findAll('button.filter-chip').find((b) => b.text().startsWith(text))!
}

beforeEach(() => {
  routeMocks.query = {}
  response.items = []
  response.total = 0
  response.projects = []
  response.counts = { all: 0, needsAttention: 0, updatesAvailable: 0, releasesAvailable: 0 }
  listWorkloads.mockReset()
  listWorkloads.mockImplementation(() => Promise.resolve({ ...response }))
})

// Filtering, counting and sorting all moved to the server when the page stopped fetching the first
// 200 services and calling that the cluster. These assert the page actually asks for what it shows,
// rather than narrowing a page it already holds.
describe('WorkloadsPage server-side filtering', () => {
  it('asks the server for the chip the URL names, including the pre-v0.6 spelling', async () => {
    routeMocks.query = { filter: 'attention' }

    mountPage()
    await flushPromises()

    expect(lastParams().chip).toBe('needsAttention')
  })

  it('re-queries with the project when a project chip is selected', async () => {
    response.projects = ['media']
    response.items = [workload()]
    response.total = 1

    const wrapper = mountPage()
    await flushPromises()

    expect(lastParams().project).toBeUndefined()

    await chipByText(wrapper, 'media').trigger('click')
    await flushPromises()

    expect(lastParams().project).toBe('media')
  })

  it('re-queries with the type when a type chip is selected', async () => {
    const wrapper = mountPage()
    await flushPromises()

    await chipByText(wrapper, 'Compose').trigger('click')
    await flushPromises()

    expect(lastParams().type).toBe('compose')
  })

  // The counts describe the whole matching set. Deriving them from the page would understate every
  // tally the moment the set is larger than one page — the exact defect this endpoint replaced.
  it('shows the server chip counts and total, not the loaded page length', async () => {
    response.items = [workload()]
    response.total = 57
    response.counts = { all: 57, needsAttention: 4, updatesAvailable: 9, releasesAvailable: 6 }

    const wrapper = mountPage()
    await flushPromises()

    expect(chipByText(wrapper, 'Needs attention').text()).toContain('4')
    expect(wrapper.find('.fb-count').text()).toContain('57')
  })

  // Two chips, two questions: a same-reference digest Runhold can apply, and a newer version only
  // an IaC change can adopt. Reading one count into the other chip would offer an action for
  // workloads that have none.
  it('counts new releases apart from available updates', async () => {
    response.items = [workload()]
    response.total = 57
    response.counts = { all: 57, needsAttention: 4, updatesAvailable: 9, releasesAvailable: 6 }

    const wrapper = mountPage()
    await flushPromises()

    expect(chipByText(wrapper, 'New release').text()).toContain('6')
    expect(chipByText(wrapper, 'Updates available').text()).toContain('9')
  })

  // The count is the server's over the whole matching set, so the filtered page has to be the
  // server's too — a client-side narrowing of the loaded page would show fewer cards than the chip
  // it was reached from claims.
  it('re-queries the server when the New release chip is selected', async () => {
    const wrapper = mountPage()
    await flushPromises()

    expect(lastParams().chip).toBe('all')

    await chipByText(wrapper, 'New release').trigger('click')
    await flushPromises()

    expect(lastParams().chip).toBe('newRelease')
  })

  it('asks the server for the New release chip a URL names', async () => {
    routeMocks.query = { filter: 'newRelease' }

    mountPage()
    await flushPromises()

    expect(lastParams().chip).toBe('newRelease')
  })

  // Load more must fetch the *next* page. Growing the limit instead would stop working at the
  // server's 500 clamp, leaving the button visible and re-rendering the same cards forever — the
  // truncation this page exists to remove, moved to a larger number.
  it('requests the next offset when loading more, at a fixed page size', async () => {
    response.items = [workload()]
    response.total = 200

    const wrapper = mountPage()
    await flushPromises()

    const first = lastParams()
    expect(first.offset ?? 0).toBe(0)

    await wrapper.find('.loadmore__btn').trigger('click')
    await flushPromises()

    expect(lastParams().offset).toBe(response.items.length)
    expect(lastParams().limit).toBe(first.limit)
  })

  it('accumulates the pages it has loaded rather than replacing them', async () => {
    listWorkloads.mockImplementation((params: ListWorkloadsParams) =>
      Promise.resolve({
        items: [workload({ id: `svc-${params.offset ?? 0}`, name: `svc-${params.offset ?? 0}` })],
        total: 3,
        projects: [],
        counts: { all: 3, needsAttention: 0, updatesAvailable: 0, releasesAvailable: 0 },
      }),
    )

    const wrapper = mountPage()
    await flushPromises()

    await wrapper.find('.loadmore__btn').trigger('click')
    await flushPromises()

    expect(wrapper.findAllComponents(WorkloadCard)).toHaveLength(2)
  })

  // A page that comes back empty ends the list whatever total says: the projection is recomputed
  // per request, so a shrinking inventory must not leave the button asking forever.
  it('stops offering more when a page comes back empty', async () => {
    let call = 0
    listWorkloads.mockImplementation(() => {
      call += 1

      return Promise.resolve({
        items: call === 1 ? [workload()] : [],
        total: 999,
        projects: [],
        counts: { all: 999, needsAttention: 0, updatesAvailable: 0, releasesAvailable: 0 },
      })
    })

    const wrapper = mountPage()
    await flushPromises()

    await wrapper.find('.loadmore__btn').trigger('click')
    await flushPromises()

    expect(wrapper.find('.loadmore__btn').exists()).toBe(false)
  })

  it('offers no load-more once the page holds every match', async () => {
    response.items = [workload()]
    response.total = 1

    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.find('.loadmore__btn').exists()).toBe(false)
  })
})

describe('WorkloadsPage project grouping', () => {
  it('groups Compose workloads under their project and lists project-less ones last', async () => {
    response.items = [
      workload({ id: 'svc-1', name: 'api', type: 'swarm' }),
      workload({ id: 'cmp_a', name: 'web', type: 'compose', project: 'media' }),
      workload({ id: 'cmp_b', name: 'db', type: 'compose', project: 'media' }),
    ]
    response.total = 3
    response.projects = ['media']

    const wrapper = mountPage()
    await flushPromises()

    const headings = wrapper.findAll('.group__head').map((h) => h.text())
    expect(headings).toHaveLength(2)
    expect(headings[0]).toContain('media')
    expect(headings[0]).toContain('2')
    expect(headings[1]).toContain('No project')
  })

  it('renders no group heading when everything falls in one group', async () => {
    response.items = [workload()]
    response.total = 1

    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.find('.group__head').exists()).toBe(false)
    expect(wrapper.findAllComponents(WorkloadCard)).toHaveLength(1)
  })

  it('passes each workload straight to its card', async () => {
    response.items = [workload({ id: 'svc-9', name: 'edge' })]
    response.total = 1

    const wrapper = mountPage()
    await flushPromises()

    const card = wrapper.findAllComponents(WorkloadCard)[0]
    expect((card.props('workload') as Workload).id).toBe('svc-9')
  })
})
