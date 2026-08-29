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
import { mount, flushPromises } from '@vue/test-utils'
import { makeTestI18n } from '@/test/i18n'
import ResourcesPage from './ResourcesPage.vue'
import ConsumersPopover from '@/components/ConsumersPopover.vue'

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

// The consumer block every non-image resource now carries. Required by the API contract, so a
// fixture without it is not a shape the page can ever receive.
const safeConsumerBlock = {
  usedBy: [] as { type: string; id: string; name: string }[],
  safeToRemove: 'safe',
  unknownReason: null,
  removalEligible: true,
  removalBlockedReason: null,
}

const resourceFixtures = {
  networks: [{
    networkId: 'net-1',
    name: 'network-a',
    driver: 'bridge',
    scope: 'local',
    attachable: true,
    internal: false,
    ...safeConsumerBlock,
  }],
  volumes: [{
    volumeName: 'volume-a',
    agentId: 'agent-1',
    driver: 'local',
    scope: 'local',
    ...safeConsumerBlock,
    lastSeenUsedAt: null,
    protected: false,
    reclaimCandidate: true,
  }],
  configs: [{
    configId: 'config-1',
    name: 'config-a',
    createdAt: '2026-01-01T00:00:00Z',
    ...safeConsumerBlock,
  }],
  secrets: [{
    secretId: 'secret-1',
    name: 'secret-a',
    createdAt: '2026-01-01T00:00:00Z',
    ...safeConsumerBlock,
  }],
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

  // The canonical prototype marks Used by sortable (numeric) on every non-image tab.
  it.each([
    ['volumes', ['Name', 'Used by']],
    ['configs', ['Name', 'Used by services']],
    ['secrets', ['Name', 'Used by services']],
  ] as const)('matches canonical sortable columns for %s', (tab, expected) => {
    route.params.type = tab
    queryItems[tab] = resourceFixtures[tab]

    const wrapper = mountPage()

    expect(wrapper.findAll('thead th.sortable').map((header) => header.text())).toEqual(expected)
  })

  it('shows available network metadata and uses the canonical sort cycle', async () => {
    route.params.type = 'networks'
    queryItems.networks = [
      { networkId: 'net-c', name: 'charlie', driver: 'overlay', scope: 'swarm', attachable: false, internal: false, ...safeConsumerBlock },
      { networkId: 'net-a', name: 'alpha', driver: 'bridge', scope: 'local', attachable: true, internal: false, ...safeConsumerBlock },
      { networkId: 'net-b', name: 'bravo', driver: 'bridge', scope: 'local', attachable: true, internal: true, ...safeConsumerBlock },
    ]

    const wrapper = mountPage()
    const headers = wrapper.findAll('thead th').map((header) => header.text())
    const rowNames = () => wrapper.findAll('tbody > tr > th.rowhead').map((cell) => cell.text())
    const nameHeader = wrapper.get('thead th.sortable')

    expect(headers).toEqual([
      'Name', 'Driver', 'Scope', 'Attachable', 'Internal', 'Used by', 'Safe to remove?', 'Actions',
    ])
    expect(wrapper.findAll('thead th.sortable')).toHaveLength(3)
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

const mixedNetworks = [
  { networkId: 'net-safe', name: 'safe-net', driver: 'bridge', scope: 'local', attachable: true, internal: false, ...safeConsumerBlock },
    {
      networkId: 'net-used',
      name: 'used-net',
      driver: 'bridge',
      scope: 'local',
      attachable: true,
      internal: false,
      usedBy: [{ type: 'container', id: 'ctr-1', name: 'web' }],
      safeToRemove: 'in-use',
      unknownReason: null,
      removalEligible: true,
      removalBlockedReason: null,
    },
    {
      networkId: 'net-unknown',
      name: 'unknown-net',
      driver: 'bridge',
      scope: 'local',
      attachable: true,
      internal: false,
      usedBy: [],
      safeToRemove: 'unknown',
      unknownReason: 'agent "agent-1" has no fresh, complete container inventory',
      removalEligible: true,
      removalBlockedReason: null,
    },
]

describe('ResourcesPage consumer safety', () => {
  it('renders each safety state distinctly, with unknown never reading as safe', () => {
    route.params.type = 'networks'
    queryItems.networks = mixedNetworks

    const wrapper = mountPage()
    const cells = wrapper.findAll('tbody td[data-label="Safe to remove?"]').map((c) => c.text())

    expect(cells).toEqual(['Safe to remove', 'In use', 'Unknown'])
  })

  it('filters to genuinely safe rows only, excluding unknown', async () => {
    route.params.type = 'networks'
    queryItems.networks = mixedNetworks

    const wrapper = mountPage()
    const chip = wrapper.get('button.filter-chip')

    // The count is the tab's safe rows, so it must not include the unknown one either.
    expect(chip.text()).toContain('1')

    await chip.trigger('click')
    expect(chip.attributes('aria-pressed')).toBe('true')

    const rowNames = wrapper.findAll('tbody > tr > th.rowhead').map((cell) => cell.text())
    expect(rowNames).toEqual(['safe-net'])
  })

  it('hides the safe-to-remove chip on the Images tab', () => {
    route.params.type = 'images'
    queryItems.images = resourceFixtures.images

    expect(mountPage().findAll('button.filter-chip')).toHaveLength(0)
  })

  it('explains why Remove is blocked, naming the resource-level reason', () => {
    route.params.type = 'networks'
    queryItems.networks = mixedNetworks

    const wrapper = mountPage()
    const reasons = wrapper.findAll('tbody td.col-actions')
      .map((cell) => cell.findComponent({ name: 'BlockedBtn' }).props('reason'))

    expect(reasons).toEqual([
      'Removal arrives in a later release',
      'In use by web — removal blocked',
      'Consumers unknown — removal blocked',
    ])
  })

  it('prefers the backend removal-blocked reason over the consumer answer', () => {
    route.params.type = 'networks'
    queryItems.networks = [{
      networkId: 'net-plugin',
      name: 'weave0',
      driver: 'weaveworks/net-plugin',
      scope: 'local',
      attachable: false,
      internal: false,
      ...safeConsumerBlock,
      removalEligible: false,
      removalBlockedReason: 'network driver "weaveworks/net-plugin" is not one Runhold supports removing',
    }]

    const wrapper = mountPage()
    const reason = wrapper.get('tbody td.col-actions')
      .findComponent({ name: 'BlockedBtn' }).props('reason')

    expect(reason).toContain('weaveworks/net-plugin')
  })

  it('matches the canonical volume column order and reclaim rendering', () => {
    route.params.type = 'volumes'
    queryItems.volumes = resourceFixtures.volumes

    const wrapper = mountPage()
    const headers = wrapper.findAll('thead th').map((header) => header.text())

    // Volumes carry their own safety surface — Protected? and Reclaim candidate? — so the generic
    // "Safe to remove?" column is deliberately absent here (Resources.jsx, resources.md).
    expect(headers).toEqual([
      'Name', 'Driver', 'Scope', 'Mountpoint', 'Used by',
      'Last seen used', 'Protected?', 'Reclaim candidate?', 'Actions',
    ])

    // Canonical forms: a badge when true, an em dash when not — never plain Yes/No.
    expect(wrapper.get('tbody td[data-label="Reclaim candidate?"] .ubadge').text()).toBe('candidate')
    expect(wrapper.get('tbody td[data-label="Protected?"]').text()).toBe('—')
  })

  it('renders the Protected chip with the globally-defined safety classes', () => {
    route.params.type = 'volumes'
    queryItems.volumes = [{ ...resourceFixtures.volumes[0], protected: true }]

    // .safe/.safe.no live in web/src/styles/badges.css, not in a scoped block: a scoped style
    // cannot reach markup another component renders, so a chip relying on one would ship
    // unstyled. Asserting the class here is what keeps that wiring honest, since textContent
    // cannot see it.
    const chip = mountPage().get('tbody td[data-label="Protected?"] span')
    expect(chip.classes()).toContain('safe')
    expect(chip.classes()).toContain('no')
    expect(chip.text()).toBe('Protected')
  })

  it('shows an explicit Unknown state on volumes, which have no safety column', () => {
    route.params.type = 'volumes'
    queryItems.volumes = [{
      ...resourceFixtures.volumes[0],
      safeToRemove: 'unknown',
      unknownReason: 'the owning agent has no fresh, complete volume and container inventory',
    }]

    const cell = mountPage().get('tbody td[data-label="Used by"]')
    expect(cell.text()).toContain('Unknown')
    expect(cell.get('.safe').classes()).toContain('unknown')
  })

  it('puts Used by before Labels on configs and secrets, as the prototype specifies', () => {
    for (const tab of ['configs', 'secrets'] as const) {
      route.params.type = tab
      queryItems[tab] = resourceFixtures[tab]

      const headers = mountPage().findAll('thead th').map((header) => header.text())
      expect(headers).toEqual([
        'Name', 'Created', 'Used by services', 'Labels', 'Safe to remove?', 'Actions',
      ])
    }
  })

  // sortResourceRows compares usedBy on array length rather than handing it to sortRows, which
  // stringifies. The shared helper happens to agree for this shape (String of an array of objects
  // grows monotonically with length), so this asserts the ordering contract rather than that one
  // branch — the explicit branch is what keeps the contract true if usedBy ever stringifies
  // differently.
  it('orders the Used by column by consumer count, both ways', async () => {
    route.params.type = 'networks'
    queryItems.networks = [2, 10, 1].map((count) => ({
      networkId: `net-${count}`,
      name: `net-${count}`,
      driver: 'bridge',
      scope: 'local',
      attachable: true,
      internal: false,
      ...safeConsumerBlock,
      usedBy: Array.from({ length: count }, (_, i) => ({
        type: 'container', id: `c-${count}-${i}`, name: `c-${count}-${i}`,
      })),
      safeToRemove: 'in-use',
    }))

    const wrapper = mountPage()
    const usedByHeader = wrapper.findAll('thead th.sortable')
      .find((th) => th.text().includes('Used by'))!

    const counts = () => wrapper.findAll('tbody td[data-label="Used by"]').map((c) => c.text())

    await usedByHeader.get('button').trigger('click')
    expect(counts()).toEqual(['1', '2', '10'])

    await usedByHeader.get('button').trigger('click')
    expect(counts()).toEqual(['10', '2', '1'])
  })

  it('does not print a settled Used by count when the evidence is incomplete', () => {
    route.params.type = 'networks'
    queryItems.networks = mixedNetworks

    const wrapper = mountPage()
    const counts = wrapper.findAll('tbody td[data-label="Used by"]').map((c) => c.text())

    // safe → 0, in-use → 1, unknown → em dash rather than a zero that reads as decided.
    expect(counts).toEqual(['0', '1', '—'])
  })

  it('names the actual consumers in the Remove tooltip', () => {
    route.params.type = 'networks'
    queryItems.networks = [{
      networkId: 'net-many',
      name: 'many',
      driver: 'bridge',
      scope: 'local',
      attachable: true,
      internal: false,
      ...safeConsumerBlock,
      safeToRemove: 'in-use',
      usedBy: ['web', 'api', 'db', 'cache'].map((name, i) => ({
        type: 'container', id: `c-${i}`, name,
      })),
    }]

    const reason = mountPage().get('tbody td.col-actions')
      .findComponent({ name: 'BlockedBtn' }).props('reason')

    expect(reason).toContain('web, api, db')
    expect(reason).toContain('+1 more')
  })
})

describe('ResourcesPage show consumers', () => {
  const usedNetwork = {
    networkId: 'net-used',
    name: 'used-net',
    driver: 'bridge',
    scope: 'local',
    attachable: true,
    internal: false,
    usedBy: [
      { type: 'container' as const, id: 'ctr-1', name: 'web' },
      { type: 'service' as const, id: 'svc-1', name: 'api' },
    ],
    safeToRemove: 'in-use',
    unknownReason: null,
    removalEligible: true,
    removalBlockedReason: null,
  }

  it('offers a Show consumers trigger on every row', () => {
    route.params.type = 'networks'
    queryItems.networks = [usedNetwork]

    const wrapper = mountPage()
    const popover = wrapper.findComponent({ name: 'ConsumersPopover' })

    expect(popover.exists()).toBe(true)
    expect(popover.props('usedBy')).toHaveLength(2)
    expect(popover.props('safeToRemove')).toBe('in-use')
  })

  it('lists each consumer with its type', async () => {
    const wrapper = mount(ConsumersPopover, {
      props: { usedBy: usedNetwork.usedBy, safeToRemove: 'in-use', unknownReason: null },
      global: { plugins: [makeTestI18n()] },
      attachTo: document.body,
    })

    try {
      expect(wrapper.get('button').attributes('aria-label')).toBe('Show consumers')

      // PopoverContent teleports out of the component root, so read it from the document.
      await wrapper.get('button').trigger('click')
      await flushPromises()

      const text = document.body.textContent ?? ''
      expect(text).toContain('Used by 2')
      expect(text).toContain('web')
      expect(text).toContain('api')
      expect(text).toContain('service')
    } finally {
      // Portalled content outlives the component, so an un-unmounted popover would leak into the
      // next test's document.body assertions.
      wrapper.unmount()
    }
  })

  it('warns that the list may be incomplete when safety is unknown', async () => {
    const wrapper = mount(ConsumersPopover, {
      props: {
        usedBy: [],
        safeToRemove: 'unknown',
        unknownReason: 'agent "agent-1" has no fresh, complete container inventory',
      },
      global: { plugins: [makeTestI18n()] },
      attachTo: document.body,
    })

    try {
      await wrapper.get('button').trigger('click')
      await flushPromises()

      expect(document.body.textContent).toContain('no fresh, complete container inventory')
    } finally {
      wrapper.unmount()
    }
  })
})
