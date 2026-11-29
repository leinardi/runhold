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
import { flushPromises } from '@vue/test-utils'
import { ref, nextTick } from 'vue'
import NodesPage from './NodesPage.vue'
import EmptyState from '@/components/EmptyState.vue'
import SearchInput from '@/components/SearchInput.vue'
import { mountWithI18n } from '@/test/mount'
import { routerAt, urlOf } from '@/test/router'
import FacetChip from '@/components/FacetChip.vue'
import { makeNode } from '@/test/fixtures'
import { useShortcutContext, __resetShortcutContext } from '@/composables/useShortcutContext'

const nodes = vi.hoisted(() => ({ items: [] as Record<string, unknown>[] }))

vi.mock('@tanstack/vue-query', () => ({
  useQuery: () => ({
    data: ref(nodes.items),
    isPending: ref(false),
    isError: ref(false),
  }),
}))

// The pressure verdict the cards render, keyed by node id.
const pressure = vi.hoisted(() => ({ byNode: {} as Record<string, 'warn' | 'danger'> }))

vi.mock('@/composables/useProblems', () => ({
  useNodeDiskPressure: () => ({ severityFor: (nodeId: string) => pressure.byNode[nodeId] }),
}))

vi.mock('@/api/nodes', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/nodes')>()),
  listNodes: vi.fn(),
}))

function node(nodeId: string, hostname: string) {
  return makeNode({ nodeId, hostname, agentStatus: 'online', addr: '10.0.0.1' })
}

// attach: shortcut registrations are located by where they sit in the document, so a page that is
// never inserted into one answers no keys.
async function mountPage(url = '/nodes') {
  return mountWithI18n(NodesPage, {
    attach: true,
    stubs: { NodeCard: true, SkeletonCard: true, EmptyState: true, SearchInput: true },
    plugins: [await routerAt(url)],
  })
}

// The page is a list, so it answers j/k (docs/features/ui/keyboard-shortcuts.md). Enter is not
// registered: a node card is a role="button" and opens itself.
describe('NodesPage keyboard list navigation', () => {
  beforeEach(() => {
    __resetShortcutContext()
    nodes.items = [node('node-a', 'alpha'), node('node-b', 'beta')]
  })

  it('walks the rendered cards', async () => {
    await mountPage()
    await flushPromises()

    const { moveFocus } = useShortcutContext()

    expect(moveFocus(1)).toBe(true)
    await nextTick()
    await nextTick()
    expect(document.activeElement?.getAttribute('data-shortcut-row')).toBe('node-a')

    moveFocus(1)
    await nextTick()
    await nextTick()
    expect(document.activeElement?.getAttribute('data-shortcut-row')).toBe('node-b')
  })

  // Every card stays reachable by Tab until the operator takes over with j/k — the cards were
  // already focusable controls, and taking that away would leave a keyboard-only operator unable to
  // reach cards 2..N at all.
  it('leaves every card in the tab order until a row is focused', async () => {
    const wrapper = await mountPage()
    await flushPromises()

    expect(wrapper.findAll('[data-shortcut-row]').map((row) => row.attributes('tabindex')))
      .toEqual(['0', '0'])

    useShortcutContext().moveFocus(1)
    await nextTick()

    expect(wrapper.findAll('[data-shortcut-row]').map((row) => row.attributes('tabindex')))
      .toEqual(['0', '-1'])
  })

  it('leaves Enter to the focused card', async () => {
    await mountPage()
    await flushPromises()

    const { moveFocus, openFocused } = useShortcutContext()
    moveFocus(1)

    expect(openFocused()).toBe(false)
  })
})

describe('NodesPage sort', () => {
  function withDisk(
    nodeId: string,
    hostname: string,
    agentStatus: string,
    diskUsedPercent: number,
    reclaimableBytes: number,
    containerCount: number | null = null,
  ) {
    return makeNode({
      nodeId,
      hostname,
      agentStatus: agentStatus as never,
      addr: '10.0.0.1',
      containerCount,
      telemetry: { diskUsedPercent, reclaimableBytes } as never,
    })
  }

  beforeEach(() => {
    __resetShortcutContext()
    pressure.byNode = { 'n-press': 'warn' }
    nodes.items = [
      withDisk('n-ok', 'alpha', 'online', 20, 1, 4),
      withDisk('n-press', 'bravo', 'online', 90, 50, 12),
      withDisk('n-deg', 'charlie', 'degraded', 40, 5, null),
      withDisk('n-off', 'delta', 'offline', 99, 999, 0),
    ]
  })

  function order(wrapper: Awaited<ReturnType<typeof mountPage>>) {
    return wrapper.findAll('[data-shortcut-row]').map((row) => row.attributes('data-shortcut-row'))
  }

  it('puts offline, then degraded, then disk pressure first by default', async () => {
    const wrapper = await mountPage()
    await flushPromises()

    expect(order(wrapper)).toEqual(['n-off', 'n-deg', 'n-press', 'n-ok'])
  })

  // An offline node's reading is frozen, so it sorts last on both disk orders.
  it.each([
    ['disk', ['n-press', 'n-deg', 'n-ok', 'n-off']],
    ['reclaim', ['n-press', 'n-deg', 'n-ok', 'n-off']],
    ['name', ['n-ok', 'n-press', 'n-deg', 'n-off']],
    // An uncounted node sorts after every counted one, including a counted zero.
    ['containers', ['n-press', 'n-ok', 'n-off', 'n-deg']],
  ])('orders by %s', async (value, expected) => {
    const wrapper = await mountPage()
    await flushPromises()

    wrapper.findComponent({ name: 'SortChip' }).vm.$emit('update:modelValue', value)
    await flushPromises()

    expect(order(wrapper)).toEqual(expected)
  })
})

// An empty list is only "filtered to nothing" when something narrows it. With no filter set there is
// nothing to clear, so the Clear filters CTA would be a button that does nothing.
describe('NodesPage empty state', () => {
  beforeEach(() => {
    __resetShortcutContext()
    nodes.items = []
  })

  it('says there are no nodes yet, with no Clear filters, when nothing is filtered', async () => {
    const wrapper = await mountPage()
    await flushPromises()

    const empty = wrapper.getComponent(EmptyState)
    expect(empty.props('heading')).toBe('No nodes yet.')
    expect(empty.props('ctaLabel')).toBeUndefined()
  })

  // The search matches on the trimmed query, so whitespace alone narrows nothing.
  it('treats a whitespace-only search as no filter', async () => {
    const wrapper = await mountPage()
    await flushPromises()

    wrapper.getComponent(SearchInput).vm.$emit('update:modelValue', '   ')
    await nextTick()

    const empty = wrapper.getComponent(EmptyState)
    expect(empty.props('heading')).toBe('No nodes yet.')
    expect(empty.props('ctaLabel')).toBeUndefined()
  })

  it('offers Clear filters once a filter narrows the list to nothing', async () => {
    const wrapper = await mountPage()
    await flushPromises()

    wrapper.getComponent(SearchInput).vm.$emit('update:modelValue', 'alpha')
    await nextTick()

    const empty = wrapper.getComponent(EmptyState)
    expect(empty.props('heading')).toBe('No nodes match these filters.')
    expect(empty.props('ctaLabel')).toBe('Clear filters')
  })
})

// Search, quick filter, role and sort live in the URL (navigation.md), so Back, reload and a shared
// link restore the view.
describe('NodesPage URL state', () => {
  beforeEach(() => {
    __resetShortcutContext()
    nodes.items = [
      makeNode({ nodeId: 'n-a', hostname: 'alpha', agentStatus: 'online', role: 'manager' }),
      makeNode({ nodeId: 'n-b', hostname: 'bravo', agentStatus: 'offline', role: 'worker' }),
      makeNode({ nodeId: 'n-c', hostname: 'charlie', agentStatus: 'online', role: 'worker' }),
    ]
  })

  function shown(wrapper: Awaited<ReturnType<typeof mountPage>>) {
    return wrapper.findAll('[data-shortcut-row]').map((row) => row.attributes('data-shortcut-row'))
  }

  it('restores search, quick filter, role and sort from the URL', async () => {
    const wrapper = await mountPage('/nodes?q=a&agent=online&role=worker&sort=name')
    await flushPromises()

    expect(wrapper.getComponent(SearchInput).props('modelValue')).toBe('a')
    expect(shown(wrapper)).toEqual(['n-c'])

    const sorted = await mountPage('/nodes?sort=name')
    await flushPromises()
    expect(shown(sorted)).toEqual(['n-a', 'n-b', 'n-c'])
  })

  // QA-155: a role the API cannot answer filtered to nothing and stayed in the URL.
  it('drops an unknown role from the URL and shows every node', async () => {
    const wrapper = await mountPage('/nodes?role=bogus')
    await flushPromises()

    expect(urlOf(wrapper.vm.$router)).toBe('/nodes')
    expect(shown(wrapper)).toHaveLength(3)
  })

  it('writes the controls back to the URL, and drops one it does not know', async () => {
    const wrapper = await mountPage('/nodes?agent=sideways')
    await flushPromises()
    expect(urlOf(wrapper.vm.$router)).toBe('/nodes')

    await wrapper.findAll('[role="radio"]').find((radio) => radio.text().startsWith('Offline'))!.trigger('click')
    wrapper.getComponent(FacetChip).vm.$emit('update:modelValue', 'worker')
    wrapper.findComponent({ name: 'SortChip' }).vm.$emit('update:modelValue', 'disk')
    await flushPromises()

    expect(urlOf(wrapper.vm.$router)).toBe('/nodes?agent=offline&role=worker&sort=disk')
  })
})
