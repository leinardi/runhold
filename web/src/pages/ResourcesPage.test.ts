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

import { ref, reactive } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { makeTestI18n } from '@/test/i18n'
import ResourcesPage from './ResourcesPage.vue'

const push = vi.fn()
const route = reactive({ params: { type: 'volumes' as string | undefined } })
const queryItems = vi.hoisted(() => ({
  networks: [] as Record<string, unknown>[],
  volumes: [] as Record<string, unknown>[],
  configs: [] as Record<string, unknown>[],
  secrets: [] as Record<string, unknown>[],
  images: [] as Record<string, unknown>[],
}))

vi.mock('vue-router', () => ({
  useRoute: () => route,
  useRouter: () => ({ push }),
}))

vi.mock('@tanstack/vue-query', () => ({
  useQuery: ({ queryKey }: { queryKey: readonly string[] }) => ({
    data: ref({ items: queryItems[queryKey[0] as keyof typeof queryItems] ?? [] }),
    isPending: ref(false),
    isError: ref(false),
  }),
  useQueryClient: () => ({ invalidateQueries: vi.fn() }),
}))

vi.mock('@/api/swarmResources', () => ({
  configKeys: { list: () => ['configs', 'list'] },
  listConfigs: vi.fn(),
  listNetworks: vi.fn(),
  listSecrets: vi.fn(),
  networkKeys: { list: () => ['networks', 'list'] },
  secretKeys: { list: () => ['secrets', 'list'] },
}))

vi.mock('@/api/volumes', () => ({
  listVolumes: vi.fn(),
  volumeKeys: { list: () => ['volumes', 'list'] },
}))

const stubs = {
  EmptyState: true,
  SearchInput: true,
}

const resourceFixtures = {
  networks: [{ networkId: 'net-1', name: 'network-a', driver: 'bridge', scope: 'local', attachable: true, internal: false }],
  volumes: [{ volumeName: 'volume-a', agentId: 'agent-1', driver: 'local', scope: 'local' }],
  configs: [{ configId: 'config-1', name: 'config-a', createdAt: '2026-01-01T00:00:00Z' }],
  secrets: [{ secretId: 'secret-1', name: 'secret-a', createdAt: '2026-01-01T00:00:00Z' }],
  images: [{ imageRef: 'registry.example/app:latest' }],
}

function mountPage() {
  return mount(ResourcesPage, { global: { stubs, plugins: [makeTestI18n()] } })
}

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', class {
    observe() {}
    disconnect() {}
  })
  route.params.type = 'volumes'
  push.mockClear()
  for (const key of Object.keys(queryItems) as (keyof typeof queryItems)[]) queryItems[key] = []
})

afterEach(() => vi.unstubAllGlobals())

describe('ResourcesPage routing', () => {
  it('uses the route type param as the active tab', () => {
    const wrapper = mountPage()
    expect(wrapper.get('button.active').text()).toContain('Volumes')
  })

  it('pushes a resource route when clicking the Configs tab', async () => {
    const wrapper = mountPage()
    const configsTab = wrapper.findAll('button.tab').find((b) => b.text().includes('Configs'))
    await configsTab!.trigger('click')
    expect(push).toHaveBeenCalledWith('/resources/configs')
  })

  it('pushes a resource route when clicking the Networks tab', async () => {
    const wrapper = mountPage()
    const networksTab = wrapper.findAll('button.tab').find((b) => b.text().includes('Networks'))
    await networksTab!.trigger('click')
    expect(push).toHaveBeenCalledWith('/resources/networks')
  })
})

describe('ResourcesPage tables', () => {
  it.each(['networks', 'volumes', 'configs', 'secrets', 'images'] as const)(
    'uses the shared table shell for %s',
    (tab) => {
      route.params.type = tab
      queryItems[tab] = resourceFixtures[tab]

      const wrapper = mountPage()

      expect(wrapper.get('.resource-table-card > .tbl-wrap > table').classes()).toEqual(
        expect.arrayContaining(['tbl', 'flip']),
      )
    },
  )

  it.each([
    ['volumes', ['Name']],
    ['configs', ['Name']],
    ['secrets', ['Name']],
  ] as const)('matches canonical sortable columns for %s', (tab, expected) => {
    route.params.type = tab
    queryItems[tab] = resourceFixtures[tab]

    const wrapper = mountPage()

    expect(wrapper.findAll('thead th.sortable').map((header) => header.text())).toEqual(expected)
  })

  it('shows available network metadata and uses the canonical sort cycle', async () => {
    route.params.type = 'networks'
    queryItems.networks = [
      { networkId: 'net-c', name: 'charlie', driver: 'overlay', scope: 'swarm', attachable: false, internal: false },
      { networkId: 'net-a', name: 'alpha', driver: 'bridge', scope: 'local', attachable: true, internal: false },
      { networkId: 'net-b', name: 'bravo', driver: 'bridge', scope: 'local', attachable: true, internal: true },
    ]

    const wrapper = mountPage()
    const headers = wrapper.findAll('thead th').map((header) => header.text())
    const rowNames = () => wrapper.findAll('tbody > tr > th.rowhead').map((cell) => cell.text())
    const nameHeader = wrapper.get('thead th.sortable')

    expect(headers).toEqual(['Name', 'Driver', 'Scope', 'Attachable', 'Internal', 'Actions'])
    expect(wrapper.findAll('thead th.sortable')).toHaveLength(2)
    expect(wrapper.findAll('tbody td[data-label="Attachable"]').map((cell) => cell.text())).toEqual(['No', 'Yes', 'Yes'])
    expect(rowNames()).toEqual(['charlie', 'alpha', 'bravo'])

    await nameHeader.get('button').trigger('click')
    expect(nameHeader.attributes('aria-sort')).toBe('ascending')
    expect(rowNames()).toEqual(['alpha', 'bravo', 'charlie'])

    await nameHeader.get('button').trigger('click')
    expect(nameHeader.attributes('aria-sort')).toBe('descending')
    expect(rowNames()).toEqual(['charlie', 'bravo', 'alpha'])

    await nameHeader.get('button').trigger('click')
    expect(nameHeader.attributes('aria-sort')).toBe('none')
    expect(rowNames()).toEqual(['charlie', 'alpha', 'bravo'])
  })
})
