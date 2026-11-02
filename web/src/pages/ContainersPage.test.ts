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
import { flushPromises } from '@vue/test-utils'
import { ref, nextTick } from 'vue'
import ContainersPage from './ContainersPage.vue'
import EmptyState from '@/components/EmptyState.vue'
import ContainerCard from '@/components/ContainerCard.vue'
import { composeWorkloadId, standaloneWorkloadId } from '@/lib/workloadId'
import { mountWithI18n } from '@/test/mount'
import { routerAt, urlOf } from '@/test/router'
import { makeContainer, makeNode } from '@/test/fixtures'
import { useShortcutContext, __resetShortcutContext } from '@/composables/useShortcutContext'
import { stubViewport } from '@/test/viewport'

const queryData = vi.hoisted(() => ({
  containers: { items: [] as Record<string, unknown>[] },
  // When set, the containers query runs its real queryFn — listAllContainers over a paged apiFetch —
  // instead of answering with the fixture above.
  runContainersQuery: false,
  agents: [] as Record<string, unknown>[],
  workloads: { items: [] as Record<string, unknown>[] },
  nodes: [] as Record<string, unknown>[],
  apiFetch: vi.fn(),
}))

// The page reads five queries with different shapes: containers, services and workloads answer
// {items}, agents and nodes answer bare arrays.
const toastError = vi.hoisted(() => vi.fn())

vi.mock('@/composables/useToast', () => ({ useToast: () => ({ error: toastError, success: vi.fn() }) }))

vi.mock('@tanstack/vue-query', () => ({
  useQuery: ({ queryKey, queryFn }: {
    queryKey: readonly unknown[]
    queryFn: (ctx: { signal?: AbortSignal }) => Promise<unknown>
  }) => {
    const kind = queryKey[0]
    if (kind === 'containers' && queryData.runContainersQuery) {
      const data = ref<unknown>(undefined)
      void queryFn({}).then((result) => { data.value = result })

      return { data, isPending: ref(false), isError: ref(false) }
    }
    const data = kind === 'containers'
      ? queryData.containers
      : kind === 'services' ? { items: [] }
        : kind === 'workloads' ? queryData.workloads
          : kind === 'agents' ? queryData.agents
            : kind === 'nodes' ? queryData.nodes : []

    return { data: ref(data), isPending: ref(false), isError: ref(false) }
  },
}))

// The containers module stays real, so the page's inventory load is exercised end to end; only the
// transport beneath it is replaced.
vi.mock('@/api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/client')>()),
  apiFetch: queryData.apiFetch,
}))

vi.mock('@/api/services', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/services')>()),
  listServices: vi.fn(),
}))

vi.mock('@/api/workloads', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/workloads')>()),
  listWorkloads: vi.fn(),
}))

vi.mock('@/api/agents', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/agents')>()),
  listAgents: vi.fn(),
}))

vi.mock('@/api/nodes', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/nodes')>()),
  listNodes: vi.fn(),
}))

function container(containerId: string, name: string) {
  return makeContainer({
    containerId,
    name,
    imageRef: 'registry.example/api:latest',
    nodeId: 'node-1',
    serviceId: null,
    composeProject: null,
    composeService: null,
    startedAt: '2026-01-01T00:00:00Z',
  })
}

// attach: shortcut registrations are located by where they sit in the document, so a page that is
// never inserted into one answers no keys.
async function mountPage(url = '/containers') {
  return mountWithI18n(ContainersPage, {
    attach: true,
    stubs: { ContainerCard: true, SkeletonCard: true, EmptyState: true },
    plugins: [await routerAt(url)],
  })
}

// The page is a list, so it answers j/k (docs/features/ui/keyboard-shortcuts.md). Enter is not
// registered: a container card is a role="button" and opens itself.
describe('ContainersPage keyboard list navigation', () => {
  beforeEach(() => {
    __resetShortcutContext()
    queryData.containers = { items: [container('ctr-a', 'alpha'), container('ctr-b', 'beta')] }
  })

  it('walks the rendered cards', async () => {
    await mountPage()
    await flushPromises()

    const { moveFocus } = useShortcutContext()

    expect(moveFocus(1)).toBe(true)
    await nextTick()
    await nextTick()
    expect(document.activeElement?.getAttribute('data-shortcut-row')).toBe('ctr-a')

    moveFocus(1)
    await nextTick()
    await nextTick()
    expect(document.activeElement?.getAttribute('data-shortcut-row')).toBe('ctr-b')
  })

  // QA-50: a focused card answers the letters its detail page binds, each going where the palette's
  // command for it goes.
  it('opens the focused card\'s inspect on its detail page with I', async () => {
    const wrapper = await mountPage()
    await flushPromises()

    const shortcuts = useShortcutContext()
    shortcuts.moveFocus(1)
    await nextTick()

    expect(shortcuts.activeContext()).toMatchObject({ entityType: 'container', actionKeys: ['L', 'T', 'I', 'R', 'X'] })
    shortcuts.runAction('I')
    await flushPromises()
    expect(wrapper.vm.$router.currentRoute.value.fullPath).toBe('/containers/ctr-a?runtime=inspect')
  })

  it('answers X on a container the viewer may not remove with the reason', async () => {
    toastError.mockClear()
    const wrapper = await mountPage()
    await flushPromises()

    const shortcuts = useShortcutContext()
    shortcuts.moveFocus(1)
    await nextTick()
    shortcuts.runAction('X')
    await flushPromises()

    expect(toastError).toHaveBeenCalledExactlyOnceWith('Admin role required')
    expect(wrapper.vm.$router.currentRoute.value.fullPath).toBe('/containers')
  })

  // The rows are what the filter left on screen, not everything the page fetched.
  it('walks only the rows the filter left', async () => {
    const wrapper = await mountPage()
    await flushPromises()

    await wrapper.find('input[type="search"]').setValue('beta')
    await flushPromises()

    const { moveFocus } = useShortcutContext()
    moveFocus(1)
    await nextTick()
    await nextTick()

    expect(document.activeElement?.getAttribute('data-shortcut-row')).toBe('ctr-b')
  })

  // `/` reaches this page's own filter through a getter that digs the field out of SearchInput's
  // root element. A getter that stops resolving fails silently — focusSearch returns false and the
  // key falls through to the command palette — so the page asserts that it resolves.
  it('lands the search key in its own filter box', async () => {
    const wrapper = await mountPage()
    await flushPromises()

    const { activeContext, focusSearch } = useShortcutContext()

    expect(activeContext().hasSearch).toBe(true)
    expect(focusSearch()).toBe(true)
    expect(document.activeElement).toBe(wrapper.get('input[type="search"]').element)
  })

  it('leaves Enter to the focused card', async () => {
    await mountPage()
    await flushPromises()

    const { moveFocus, openFocused } = useShortcutContext()
    moveFocus(1)

    expect(openFocused()).toBe(false)
  })
})

// viewports.md: on a phone the filters collapse into a bottom sheet behind a "Filters (n)" button,
// and the search box stays visible beside it.
describe('ContainersPage filter sheet', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('leaves the controls in the filter bar on a wide viewport', async () => {
    stubViewport(false)

    const wrapper = await mountPage()
    await flushPromises()

    expect(wrapper.findAll('[role="radio"]').length).toBeGreaterThan(0)
    expect(wrapper.findAll('.facet-chip').length).toBeGreaterThan(0)
    expect(wrapper.text()).not.toContain('Filters')
  })

  it('collapses them behind the button on a phone, keeping search visible', async () => {
    stubViewport(true)

    const wrapper = await mountPage()
    await flushPromises()

    expect(wrapper.findAll('[role="radio"]')).toHaveLength(0)
    expect(wrapper.find('input[type="search"]').exists()).toBe(true)
    expect(wrapper.get('.filtersheet__trigger').text()).toContain('Filters')

    await wrapper.get('.filtersheet__trigger').trigger('click')
    await flushPromises()

    expect(document.querySelectorAll('.filtersheet__body [role="radio"]').length).toBeGreaterThan(0)
    expect(document.querySelectorAll('.filtersheet__body .facet-chip').length).toBeGreaterThan(0)
  })

  it('counts the control that is narrowing the list', async () => {
    stubViewport(true)

    const wrapper = await mountPage()
    await flushPromises()

    expect(wrapper.get('.filtersheet__trigger').text()).toContain('Filters')
    expect(wrapper.get('.filtersheet__trigger').text()).not.toContain('(1)')

    await wrapper.get('.filtersheet__trigger').trigger('click')
    await flushPromises()

    const running = [...document.querySelectorAll<HTMLElement>('.filtersheet__body [role="radio"]')]
      .find((chip) => chip.textContent?.includes('Running'))
    running!.click()
    await flushPromises()

    expect(wrapper.get('.filtersheet__trigger').text()).toContain('Filters (1)')
  })
})

// The grid filters and sorts client-side, so it must hold the whole inventory: sorted over the first
// page alone, an exited container on page two would never lead the grid.
describe('ContainersPage inventory and sort', () => {
  const inventory = Array.from({ length: 700 }, (_, i) =>
    makeContainer({
      containerId: `ctr-${String(i).padStart(3, '0')}`,
      name: `app-${String(i).padStart(3, '0')}`,
      nodeId: 'node-1',
      // The one failed container sits on the second page of 500.
      status: i === 650 ? 'exited' : 'running',
      createdAt: new Date(Date.UTC(2026, 0, 1, 0, i)).toISOString(),
    }))

  beforeEach(() => {
    __resetShortcutContext()
    queryData.runContainersQuery = true
    queryData.apiFetch.mockReset().mockImplementation((url: string) => {
      const params = new URL(url, 'http://x').searchParams
      const limit = Number(params.get('limit'))
      const offset = Number(params.get('offset') ?? 0)

      return Promise.resolve({ items: inventory.slice(offset, offset + limit), total: inventory.length })
    })
  })

  afterEach(() => {
    queryData.runContainersQuery = false
  })

  function renderedIds(wrapper: Awaited<ReturnType<typeof mountPage>>) {
    return wrapper.findAll('[data-shortcut-row]').map((card) => card.attributes('data-shortcut-row'))
  }

  it('pages through the whole inventory', async () => {
    const wrapper = await mountPage()
    await flushPromises()

    expect(queryData.apiFetch).toHaveBeenCalledTimes(2)
    expect(queryData.apiFetch.mock.calls[1]![0]).toContain('offset=500')
    expect(renderedIds(wrapper)).toHaveLength(700)
    expect(wrapper.get('.fb-count').text()).toBe('700 of 700')
  })

  it('leads with an exited container from the second page', async () => {
    const wrapper = await mountPage()
    await flushPromises()

    expect(renderedIds(wrapper)[0]).toBe('ctr-650')
  })

  it('offers the kit orders and applies newest first', async () => {
    const wrapper = await mountPage()
    await flushPromises()

    expect(wrapper.get('.sort-chip').text()).toContain('Attention first')

    const chip = wrapper.findComponent({ name: 'SortChip' })
    expect(chip.props('options').map((o: { value: string }) => o.value))
      .toEqual(['attention', 'name', 'workload', 'node', 'restarts', 'newest'])
    chip.vm.$emit('update:modelValue', 'newest')
    await flushPromises()

    expect(renderedIds(wrapper)[0]).toBe('ctr-699')
  })

  // Sort is order, not narrowing: it must not make the bar dirty, and Clear filters keeps it.
  it('keeps the chosen order through Clear filters', async () => {
    const wrapper = await mountPage()
    await flushPromises()

    wrapper.findComponent({ name: 'SortChip' }).vm.$emit('update:modelValue', 'restarts')
    await flushPromises()
    expect(wrapper.find('.fb-clear').exists()).toBe(false)

    await wrapper.find('input[type="search"]').setValue('app')
    await wrapper.get('.fb-clear').trigger('click')
    await flushPromises()

    expect(wrapper.get('.sort-chip').text()).toContain('Restarts high–low')
  })
})

describe('ContainersPage attention tiers', () => {
  beforeEach(() => {
    __resetShortcutContext()
  })

  afterEach(() => {
    queryData.agents = []
  })

  it('orders failed, then restarting, unhealthy or stale, then starting, then running', async () => {
    // The same offline-node input the card's stale marker reads.
    queryData.agents = [{ agentId: 'agent-2', nodeId: 'node-2', status: 'offline' }]
    queryData.containers = {
      items: [
        makeContainer({ containerId: 'ok', name: 'a-ok', status: 'running' }),
        makeContainer({ containerId: 'created', name: 'b-created', status: 'created' }),
        makeContainer({ containerId: 'unhealthy', name: 'c-unhealthy', status: 'running', healthStatus: 'unhealthy' }),
        makeContainer({ containerId: 'restarted', name: 'd-restarted', status: 'running', restartCount: 3 }),
        makeContainer({ containerId: 'dead', name: 'e-dead', status: 'dead' }),
        makeContainer({ containerId: 'stale', name: 'f-stale', status: 'running', nodeId: 'node-2' }),
      ],
    }

    const wrapper = await mountPage()
    await flushPromises()

    expect(wrapper.findAll('[data-shortcut-row]').map((c) => c.attributes('data-shortcut-row')))
      .toEqual(['dead', 'unhealthy', 'restarted', 'stale', 'created', 'ok'])
  })

  // D-6: a deliberate stop and a replaced task are end states and stay steady with a clean exit,
  // while an OOM kill, a failed task and an exit nothing explains take the failed tier.
  it('keeps stopped, replaced and complete steady and fails an OOM kill or an error exit', async () => {
    queryData.containers = {
      items: [
        makeContainer({ containerId: 'stopped', name: 'a-stopped', status: 'exited', exitCode: 137, oomKilled: false }),
        makeContainer({
          containerId: 'replaced', name: 'b-replaced', status: 'exited', exitCode: 2,
          taskState: 'shutdown', taskDesiredState: 'shutdown',
        }),
        makeContainer({ containerId: 'complete', name: 'c-complete', status: 'exited', exitCode: 0 }),
        makeContainer({ containerId: 'oom', name: 'x-oom', status: 'exited', exitCode: 137, oomKilled: true }),
        makeContainer({
          containerId: 'task-failed', name: 'y-task-failed', status: 'exited', exitCode: 137,
          taskState: 'failed', taskDesiredState: 'shutdown',
        }),
        makeContainer({ containerId: 'error-exit', name: 'z-error-exit', status: 'exited', exitCode: 3 }),
      ],
    }

    const wrapper = await mountPage()
    await flushPromises()

    expect(wrapper.findAll('[data-shortcut-row]').map((c) => c.attributes('data-shortcut-row')))
      .toEqual(['oom', 'task-failed', 'error-exit', 'stopped', 'replaced', 'complete'])
  })
})

// An empty list is only "filtered to nothing" when something narrows it. With no filter set there is
// nothing to clear, so the Clear filters CTA would be a button that does nothing.
describe('ContainersPage empty state', () => {
  beforeEach(() => {
    __resetShortcutContext()
    queryData.containers = { items: [] }
  })

  it('says there are no containers yet, with no Clear filters, when nothing is filtered', async () => {
    const wrapper = await mountPage()
    await flushPromises()

    const empty = wrapper.getComponent(EmptyState)
    expect(empty.props('heading')).toBe('No containers yet.')
    expect(empty.props('ctaLabel')).toBeUndefined()
  })

  // The search matches on the trimmed query, so whitespace alone narrows nothing.
  it('treats a whitespace-only search as no filter', async () => {
    const wrapper = await mountPage()
    await flushPromises()

    await wrapper.find('input[type="search"]').setValue('   ')

    const empty = wrapper.getComponent(EmptyState)
    expect(empty.props('heading')).toBe('No containers yet.')
    expect(empty.props('ctaLabel')).toBeUndefined()
  })

  it('offers Clear filters once a filter narrows the list to nothing', async () => {
    const wrapper = await mountPage()
    await flushPromises()

    await wrapper.find('input[type="search"]').setValue('app')

    const empty = wrapper.getComponent(EmptyState)
    expect(empty.props('heading')).toBe('No containers match these filters.')
    expect(empty.props('ctaLabel')).toBe('Clear filters')
  })
})

// QA-79: the search matches what a card shows: the node's name rather than its ID, the owning
// workload whatever its kind, and the container ID by prefix, the way Docker accepts one.
describe('ContainersPage search', () => {
  beforeEach(() => {
    __resetShortcutContext()
    queryData.nodes = [makeNode({ nodeId: 'node-1', hostname: 'castor' }), makeNode({ nodeId: 'node-2', hostname: 'pollux' })]
    queryData.containers = { items: [
      { ...container('3f9a0c1d2e3f', 'alpha'), nodeId: 'node-1' },
      { ...container('7b2c4d6e8f00', 'media-web-1'), nodeId: 'node-2', composeProject: 'media', composeService: 'frontend' },
    ] }
  })

  afterEach(() => {
    queryData.nodes = []
  })

  async function shownFor(query: string) {
    const wrapper = await mountPage()
    await flushPromises()
    await wrapper.find('input[type="search"]').setValue(query)
    await flushPromises()

    return wrapper.findAll('[data-shortcut-row]').map((row) => row.attributes('data-shortcut-row'))
  }

  it('matches the node by its name, not its ID', async () => {
    expect(await shownFor('POLLUX')).toEqual(['7b2c4d6e8f00'])
    expect(await shownFor('node-2')).toEqual([])
  })

  it('matches the container ID by prefix only', async () => {
    expect(await shownFor('3f9a')).toEqual(['3f9a0c1d2e3f'])
    expect(await shownFor('0c1d')).toEqual([])
  })

  it('matches a Compose container by its owning service', async () => {
    expect(await shownFor('frontend')).toEqual(['7b2c4d6e8f00'])
  })
})

// Search, quick filter, node and sort live in the URL (navigation.md), so Back, reload and a shared
// link restore the view.
describe('ContainersPage URL state', () => {
  beforeEach(() => {
    __resetShortcutContext()
    queryData.containers = {
      items: [
        makeContainer({ containerId: 'ctr-a', name: 'alpha', nodeId: 'node-1', imageRef: 'reg/x:1' }),
        makeContainer({ containerId: 'ctr-b', name: 'banana', nodeId: 'node-2', imageRef: 'reg/x:1', status: 'exited' }),
        makeContainer({ containerId: 'ctr-c', name: 'cherry', nodeId: 'node-2', imageRef: 'reg/x:1' }),
        makeContainer({ containerId: 'ctr-d', name: 'date', nodeId: 'node-2', imageRef: 'reg/x:1' }),
      ],
    }
  })

  function shown(wrapper: Awaited<ReturnType<typeof mountPage>>) {
    return wrapper.findAll('[data-shortcut-row]').map((card) => card.attributes('data-shortcut-row'))
  }

  it('restores search, quick filter, node and sort from the URL', async () => {
    const wrapper = await mountPage('/containers?q=a&status=running&node=node-2&sort=name')
    await flushPromises()

    expect((wrapper.get('input[type="search"]').element as HTMLInputElement).value).toBe('a')
    expect(shown(wrapper)).toEqual(['ctr-d'])
  })

  it('writes the controls back to the URL', async () => {
    const wrapper = await mountPage()
    await flushPromises()

    await wrapper.findAll('[role="radio"]').find((radio) => radio.text().startsWith('Not running'))!.trigger('click')
    wrapper.findComponent({ name: 'SortChip' }).vm.$emit('update:modelValue', 'name')
    await flushPromises()

    expect(urlOf(wrapper.vm.$router)).toBe('/containers?status=not-running&sort=name')
  })

  // The jump from a node that has since gone offline, or lost its containers: its menu entry is
  // gone, but the chip still says which node the grid is narrowed to.
  it('shows a node the menu no longer offers as itself', async () => {
    const wrapper = await mountPage('/containers?node=node-gone')
    await flushPromises()

    expect(shown(wrapper)).toEqual([])
    expect(wrapper.get('.facet-chip').text()).toContain('node-gone')
    expect(wrapper.get('.facet-chip').classes()).toContain('facet-chip--active')
  })
})

// The Update field shows the owning workload's answer. Compose and standalone workloads have
// carried their own update state since v0.6 Phase 6, so their containers show it.
describe('ContainersPage update state', () => {
  afterEach(() => {
    queryData.workloads = { items: [] }
  })

  it('gives a Compose container its workload\u2019s update state', async () => {
    const member = { ...container('ctr-c', 'infra-coredns-1'), agentId: 'agent-1', composeProject: 'infra', composeService: 'coredns' }
    queryData.containers = { items: [member] }
    queryData.workloads = {
      items: [{
        id: composeWorkloadId('agent-1', 'infra', 'coredns'),
        updateState: 'current',
        updateDecision: 'skipped',
        updateReason: 'running digest matches remote digest',
      }],
    }

    const wrapper = await mountPage()
    await flushPromises()

    expect(wrapper.findComponent(ContainerCard).props('workload')).toEqual({
      id: 'coredns',
      type: 'compose',
      update: { updateStatus: 'current', decision: 'skipped', reason: 'running digest matches remote digest', release: undefined },
    })
  })

  // A standalone container is its own workload, which carries an update state like any other.
  it('gives a standalone container its workload\u2019s update state', async () => {
    const solo = { ...container('ctr-s', 'open-speed-test'), agentId: 'agent-1' }
    queryData.containers = { items: [solo] }
    queryData.workloads = {
      items: [{ id: standaloneWorkloadId('agent-1', 'ctr-s'), updateState: 'monitor' }],
    }

    const wrapper = await mountPage()
    await flushPromises()

    expect(wrapper.findComponent(ContainerCard).props('workload')).toEqual({
      id: 'open-speed-test',
      type: 'standalone',
      update: { updateStatus: 'monitor', decision: undefined, reason: undefined, release: undefined },
    })
  })

  it('leaves a standalone container without one when its workload has none', async () => {
    queryData.containers = { items: [container('ctr-s', 'open-speed-test')] }

    const wrapper = await mountPage()
    await flushPromises()

    expect(wrapper.findComponent(ContainerCard).props('workload')).toEqual({ id: 'open-speed-test', type: 'standalone' })
  })
})
