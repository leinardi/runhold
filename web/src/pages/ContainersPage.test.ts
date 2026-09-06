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
import { mount, flushPromises } from '@vue/test-utils'
import { ref, nextTick } from 'vue'
import ContainersPage from './ContainersPage.vue'
import { makeTestI18n } from '@/test/i18n'
import { useShortcutContext, __resetShortcutContext } from '@/composables/useShortcutContext'
import { COMPACT_QUERY } from '@/composables/useMediaQuery'

const queryData = vi.hoisted(() => ({
  containers: { items: [] as Record<string, unknown>[] },
}))

// The page seeds its node facet from ?node=, which is where "View containers on this node" lands.
const routeMocks = vi.hoisted(() => ({ query: {} as Record<string, unknown> }))

vi.mock('vue-router', () => ({ useRoute: () => routeMocks }))

// The page reads four queries with different shapes: containers and services answer {items}, agents
// and nodes answer bare arrays.
vi.mock('@tanstack/vue-query', () => ({
  useQuery: ({ queryKey }: { queryKey: readonly unknown[] }) => {
    const kind = queryKey[0]
    const data = kind === 'containers'
      ? queryData.containers
      : kind === 'services' ? { items: [] } : []

    return { data: ref(data), isPending: ref(false), isError: ref(false) }
  },
}))

vi.mock('@/api/containers', () => ({
  containerKeys: { list: (params?: unknown) => ['containers', 'list', params ?? {}] },
  listContainers: vi.fn(),
}))

vi.mock('@/api/services', () => ({
  serviceKeys: { list: (params?: unknown) => ['services', 'list', params ?? {}] },
  listServices: vi.fn(),
}))

vi.mock('@/api/agents', () => ({
  agentKeys: { list: () => ['agents', 'list'] },
  listAgents: vi.fn(),
}))

vi.mock('@/api/nodes', () => ({
  nodeKeys: { list: () => ['nodes', 'list'] },
  listNodes: vi.fn(),
}))

function container(containerId: string, name: string) {
  return {
    containerId,
    name,
    imageRef: 'registry.example/api:latest',
    status: 'running',
    nodeId: 'node-1',
    agentId: 'agent-1',
    serviceId: null,
    composeProject: null,
    composeService: null,
    startedAt: '2026-01-01T00:00:00Z',
  }
}

// attach: shortcut registrations are located by where they sit in the document, so a page that is
// never inserted into one answers no keys.
function mountPage() {
  return mount(ContainersPage, {
    attachTo: document.body,
    global: {
      stubs: { ContainerCard: true, SkeletonCard: true, EmptyState: true },
      plugins: [makeTestI18n()],
    },
  })
}

// The page is a list, so it answers j/k (docs/features/ui/keyboard-shortcuts.md). Enter is not
// registered: a container card is a role="button" and opens itself — including its own rule about
// whether the destination is the owning Swarm workload or the container.
describe('ContainersPage keyboard list navigation', () => {
  beforeEach(() => {
    __resetShortcutContext()
    queryData.containers = { items: [container('ctr-a', 'alpha'), container('ctr-b', 'beta')] }
  })

  it('walks the rendered cards', async () => {
    const wrapper = mountPage()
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

    wrapper.unmount()
  })

  // The rows are what the filter left on screen, not everything the page fetched.
  it('walks only the rows the filter left', async () => {
    const wrapper = mountPage()
    await flushPromises()

    await wrapper.find('input[type="search"]').setValue('beta')
    await flushPromises()

    const { moveFocus } = useShortcutContext()
    moveFocus(1)
    await nextTick()
    await nextTick()

    expect(document.activeElement?.getAttribute('data-shortcut-row')).toBe('ctr-b')

    wrapper.unmount()
  })

  it('leaves Enter to the focused card', async () => {
    const wrapper = mountPage()
    await flushPromises()

    const { moveFocus, openFocused } = useShortcutContext()
    moveFocus(1)

    expect(openFocused()).toBe(false)

    wrapper.unmount()
  })
})

// viewports.md: on a phone the filters collapse into a bottom sheet behind a "Filters (n)" button,
// and the search box stays visible beside it.
describe('ContainersPage filter sheet', () => {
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

  it('leaves the controls in the filter bar on a wide viewport', async () => {
    setViewport(false)

    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.findAll('[role="radio"]').length).toBeGreaterThan(0)
    expect(wrapper.findAll('.facet-chip').length).toBeGreaterThan(0)
    expect(wrapper.text()).not.toContain('Filters')

    wrapper.unmount()
  })

  it('collapses them behind the button on a phone, keeping search visible', async () => {
    setViewport(true)

    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.findAll('[role="radio"]')).toHaveLength(0)
    expect(wrapper.find('input[type="search"]').exists()).toBe(true)
    expect(wrapper.get('.filtersheet__trigger').text()).toContain('Filters')

    await wrapper.get('.filtersheet__trigger').trigger('click')
    await flushPromises()

    expect(document.querySelectorAll('.filtersheet__body [role="radio"]').length).toBeGreaterThan(0)
    expect(document.querySelectorAll('.filtersheet__body .facet-chip').length).toBeGreaterThan(0)

    wrapper.unmount()
  })

  it('counts the control that is narrowing the list', async () => {
    setViewport(true)

    const wrapper = mountPage()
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

    wrapper.unmount()
  })
})
