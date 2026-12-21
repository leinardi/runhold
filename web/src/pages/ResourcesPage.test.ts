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

import { ref, computed, nextTick } from 'vue'
import type { Router } from 'vue-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { toast as sonner } from 'vue-sonner'
import { i18n, type Locale } from '@/i18n'
import '@/test/inLocale'
import { mountWithI18n } from '@/test/mount'
import { routerAt, urlOf } from '@/test/router'
import { makeConfig, makeNetwork, makeSecret, makeVolume } from '@/test/fixtures'
import ResourcesPage from './ResourcesPage.vue'
import type { RuntimePanelTarget } from '@/lib/runtimePanelTarget'
import EmptyState from '@/components/EmptyState.vue'
import SearchInput from '@/components/SearchInput.vue'
import { deleteNetwork, deleteVolume, checkImage } from '@/api/mutations'
import { agentKeys } from '@/api/agents'
import { nodeKeys } from '@/api/nodes'
import { useShortcutContext, __resetShortcutContext } from '@/composables/useShortcutContext'

const panelMocks = vi.hoisted(() => ({ openRuntimePanel: vi.fn() }))

vi.mock('@/composables/useRuntimePanel', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/composables/useRuntimePanel')>()),
  openRuntimePanel: panelMocks.openRuntimePanel,
}))
// The tab the next mountPage opens the page on, and the router it opened it with.
let startTab = 'volumes'
let router: Router
let localized: VueWrapper | undefined
const queryItems = vi.hoisted(() => ({
  networks: [] as Record<string, unknown>[],
  volumes: [] as Record<string, unknown>[],
  configs: [] as Record<string, unknown>[],
  secrets: [] as Record<string, unknown>[],
  images: [] as Record<string, unknown>[],
}))

// The query functions the page registered, by key root, so a test can run one against the API.
const queryFns = vi.hoisted(() => ({} as Record<string, (ctx: { signal: AbortSignal }) => Promise<unknown>>))

// A query held back by `enabled` answers nothing, as TanStack's would.
vi.mock('@tanstack/vue-query', () => ({
  useQuery: ({ queryKey, queryFn, enabled }: {
    queryKey: readonly string[]
    queryFn: (ctx: { signal: AbortSignal }) => Promise<unknown>
    enabled?: { value: boolean }
  }) => {
    queryFns[queryKey[0]!] = queryFn

    return {
      // The node and agent lists the expanded platforms name hosts from answer bare arrays.
      data: ref(enabled?.value === false
        ? undefined
        : [nodeKeys.all[0], agentKeys.all[0]].includes(queryKey[0] as never) ? [] : { items: queryItems[queryKey[0] as keyof typeof queryItems] ?? [] }),
      isPending: ref(false),
      isError: ref(false),
    }
  },
  useQueryClient: () => ({ invalidateQueries: vi.fn() }),
}))

const apiFetch = vi.hoisted(() => vi.fn())

vi.mock('@/api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/client')>()),
  apiFetch,
}))

const sessionState = vi.hoisted(() => ({ admin: true }))

vi.mock('@/composables/useSession', () => ({
  useSession: () => ({ isAdmin: computed(() => sessionState.admin), isSessionPending: computed(() => false) }),
}))

vi.mock('@/api/mutations', () => ({
  checkImage: vi.fn(),
  deleteNetwork: vi.fn(() => Promise.resolve({ operationId: 'op-1', status: 'accepted' })),
  deleteVolume: vi.fn(() => Promise.resolve({ operationId: 'op-1', status: 'accepted' })),
  deleteConfig: vi.fn(() => Promise.resolve({ operationId: 'op-1', status: 'accepted' })),
  deleteSecret: vi.fn(() => Promise.resolve({ operationId: 'op-1', status: 'accepted' })),
}))

const stubs = {
  EmptyState: true,
  SearchInput: true,
}

// The consumer block every non-image resource now carries. Required by the API contract, so a
// fixture without it is not a shape the page can ever receive.
const safeConsumerBlock = {
  usedBy: [] as { type: 'container' | 'service'; id: string; name: string }[],
  safeToRemove: 'safe',
  unknownReason: null,
  removalBlockedReason: null,
  removalEligible: true,
} as const

const resourceFixtures = {
  networks: [makeNetwork({
    name: 'network-a',
    driver: 'bridge',
    scope: 'local',
    attachable: true,
    internal: false,
    ...safeConsumerBlock,
  })],
  volumes: [makeVolume({
    volumeName: 'volume-a',
    ...safeConsumerBlock,
    lastSeenUsedAt: null,
    reclaimCandidate: true,
  })],
  configs: [makeConfig({
    configId: 'config-1',
    name: 'config-a',
    createdAt: '2026-01-01T00:00:00Z',
    ...safeConsumerBlock,
  })],
  secrets: [makeSecret({
    secretId: 'secret-1',
    name: 'secret-a',
    createdAt: '2026-01-01T00:00:00Z',
    ...safeConsumerBlock,
  })],
  images: [{ imageRef: 'registry.example/app:latest', usedBy: [] }],
}

// attach: shortcut registrations are located by where they sit in the document, so a page that is
// never inserted into one answers no keys. Only the keyboard tests need it.
async function mountPage(attach = false, url = `/resources/${startTab}`) {
  router = await routerAt(url)

  return mountWithI18n(ResourcesPage, { stubs, attach, plugins: [router] })
}

// The page with the app's own i18n, in the language that is set to. Every other test reads English.
async function mountPageIn(locale: Locale, url: string) {
  i18n.global.locale.value = locale
  router = await routerAt(url)
  localized = mount(ResourcesPage, { global: { stubs, plugins: [router, i18n] } })

  return localized
}

// The removal preflight portals into the body, so what it says is read from the document.
function modalText(): string {
  return document.querySelector('.modal')?.textContent ?? ''
}

function verdictText(): string {
  return document.querySelector('.preflight .pf-v.bad')?.textContent ?? ''
}

function confirmButton(): HTMLButtonElement {
  const buttons = document.querySelectorAll<HTMLButtonElement>('.modal .mf button')

  return buttons[buttons.length - 1]!
}

function removalDialog(wrapper: VueWrapper) {
  return wrapper.findComponent({ name: 'ResourceRemovalDialog' })
}

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', class {
    observe() {}
    disconnect() {}
  })
  startTab = 'volumes'
  sessionState.admin = true
  __resetShortcutContext()
  for (const key of Object.keys(queryItems) as (keyof typeof queryItems)[]) queryItems[key] = []
})

afterEach(() => {
  vi.unstubAllGlobals()
  localized?.unmount()
  localized = undefined
  i18n.global.locale.value = 'en'
})

// A server holding `count` rows of every kind, answering each request with the window it asks for.
function serveRows(count: number) {
  apiFetch.mockImplementation((url: string) => {
    const q = new URL(url, 'http://x').searchParams
    const offset = Number(q.get('offset') ?? 0)
    const limit = Number(q.get('limit') ?? 100)
    const window = Math.max(0, Math.min(limit, count - offset))

    return Promise.resolve({ items: Array.from({ length: window }, (_, i) => ({ id: offset + i })), total: count })
  })
}

describe('ResourcesPage lists', () => {
  // The API answers 100 rows when no limit is asked for, and a lab node holds 961 volumes: every tab
  // must page past that, or its table, its count and its filters describe the first hundred.
  it.each(['networks', 'volumes', 'configs', 'secrets'])('fetches every %s, page by page', async (kind) => {
    apiFetch.mockReset()
    serveRows(961)
    await mountPage()

    const result = await queryFns[kind]!({ signal: new AbortController().signal }) as { items: unknown[] }

    expect(result.items).toHaveLength(961)
    expect(apiFetch.mock.calls.map((call) => new URL(call[0] as string, 'http://x').searchParams.get('offset')))
      .toEqual(['0', '500'])
  })
})

describe('ResourcesPage routing', () => {
  it('uses the route type param as the active tab', async () => {
    const wrapper = await mountPage()
    expect(wrapper.get('button.active').text()).toContain('Volumes')
  })

  // The tab's id is English: a filter built from it read "Filtra networks per nome".
  it.each([
    ['en', 'Filter networks by name…', 'Filter networks'],
    ['it', 'Filtra reti per nome…', 'Filtra reti'],
    ['de', 'Netzwerke nach Namen filtern…', 'Netzwerke filtern'],
  ] as const)('names the filtered tab in the language of the console: %s', async (locale, placeholder, label) => {
    const wrapper = await mountPageIn(locale, '/resources/networks')

    expect(wrapper.findComponent(SearchInput).props('placeholder')).toBe(placeholder)
    expect(wrapper.findComponent({ name: 'FilterBar' }).props('label')).toBe(label)
  })

  // QA-183: the active tab is named to assistive tech, not only drawn.
  it('marks the active tab selected in a named tab list', async () => {
    const wrapper = await mountPage()

    expect(wrapper.get('[role="tablist"]').attributes('aria-label')).toBe('Resource types')
    const tabs = wrapper.findAll('[role="tab"]')
    expect(tabs.map((tab) => tab.attributes('aria-selected'))).toEqual(
      tabs.map((tab) => String(tab.text().includes('Volumes'))),
    )
  })

  // QA-155: a sort key no tab has is dropped from the URL rather than kept as an inert parameter.
  it('drops an unknown sort key from the URL', async () => {
    await mountPage(false, '/resources/networks?sort=bogus&dir=asc&q=net')
    await flushPromises()

    expect(urlOf(router)).toBe('/resources/networks?q=net&dir=asc')
  })

  // Q-3: the palette's Re-check all images lands on the Images tab and opens its confirmation, for
  // an admin; the link is consumed either way.
  it('opens the re-check-all confirmation from its deep link, for an admin only', async () => {
    sessionState.admin = true
    const admin = await mountPage(true, '/resources/images?confirm=check-all')
    await flushPromises()
    expect(document.body.textContent).toContain('Re-check every image for updates?')
    expect(urlOf(router)).toBe('/resources/images')
    admin.unmount()

    sessionState.admin = false
    const viewer = await mountPage(true, '/resources/images?confirm=check-all')
    await flushPromises()
    expect(document.body.textContent).not.toContain('Re-check every image for updates?')
    expect(urlOf(router)).toBe('/resources/images')
    viewer.unmount()
  })

  it('pushes a resource route when clicking the Configs tab', async () => {
    const wrapper = await mountPage()
    const configsTab = wrapper.findAll('button.tab').find((b) => b.text().includes('Configs'))
    await configsTab!.trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/resources/configs')
  })

  it('pushes a resource route when clicking the Networks tab', async () => {
    const wrapper = await mountPage()
    const networksTab = wrapper.findAll('button.tab').find((b) => b.text().includes('Networks'))
    await networksTab!.trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/resources/networks')
  })
})

describe('ResourcesPage tables', () => {
  it.each(['networks', 'volumes', 'configs', 'secrets', 'images'] as const)(
    'uses the shared table shell for %s',
    async (tab) => {
      startTab = tab
      queryItems[tab] = resourceFixtures[tab]

      const wrapper = await mountPage()

      expect(wrapper.get('.resource-table-card > .tbl-wrap > table').classes()).toEqual(
        expect.arrayContaining(['tbl', 'flip']),
      )
    },
  )

  // A per-row name tells the row toolbars apart for a screen reader, as on the Images tab.
  it.each([
    ['networks', 'network-a'],
    ['volumes', 'volume-a'],
    ['configs', 'config-a'],
    ['secrets', 'secret-a'],
  ] as const)('names the %s row toolbar after its resource', async (tab, name) => {
    startTab = tab
    queryItems[tab] = resourceFixtures[tab]

    const wrapper = await mountPage()

    expect(wrapper.get('tbody [role="toolbar"]').attributes('aria-label')).toBe(`Actions for ${name}`)
  })

  // Used by sorts numerically on every non-image tab.
  it.each([
    ['volumes', ['Name', 'Used by']],
    ['configs', ['Name', 'Used by services']],
    ['secrets', ['Name', 'Used by services']],
  ] as const)('matches canonical sortable columns for %s', async (tab, expected) => {
    startTab = tab
    queryItems[tab] = resourceFixtures[tab]

    const wrapper = await mountPage()

    expect(wrapper.findAll('thead th.sortable').map((header) => header.text())).toEqual(expected)
  })

  it('shows available network metadata and uses the canonical sort cycle', async () => {
    startTab = 'networks'
    queryItems.networks = [
      { networkId: 'net-c', name: 'charlie', driver: 'overlay', scope: 'swarm', attachable: false, internal: false, ...safeConsumerBlock },
      { networkId: 'net-a', name: 'alpha', driver: 'bridge', scope: 'local', attachable: true, internal: false, ...safeConsumerBlock },
      { networkId: 'net-b', name: 'bravo', driver: 'bridge', scope: 'local', attachable: true, internal: true, ...safeConsumerBlock },
    ]

    const wrapper = await mountPage()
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
  it('renders each safety state distinctly, with unknown never reading as safe', async () => {
    startTab = 'networks'
    queryItems.networks = mixedNetworks

    const wrapper = await mountPage()
    const cells = wrapper.findAll('tbody td[data-label="Safe to remove?"]').map((c) => c.text())

    expect(cells).toEqual(['Safe to remove', 'In use', 'Unknown'])
  })

  it('filters to genuinely safe rows only, excluding unknown', async () => {
    startTab = 'networks'
    queryItems.networks = mixedNetworks

    const wrapper = await mountPage()
    const chip = wrapper.get('button.filter-chip')

    // The count is the tab's safe rows, so it must not include the unknown one either.
    expect(chip.text()).toContain('1')

    await chip.trigger('click')
    expect(chip.attributes('aria-pressed')).toBe('true')

    const rowNames = wrapper.findAll('tbody > tr > th.rowhead').map((cell) => cell.text())
    expect(rowNames).toEqual(['safe-net'])
  })

  // Images has no consumer-safety verdict, so it gets no safe-to-remove chip. It gets the one chip
  // only it can answer instead: the rows whose last check failed.
  // QA-183: the multi-arch expander says whether its platforms are shown.
  it('says whether a multi-arch image is expanded', async () => {
    startTab = 'images'
    queryItems.images = [{ ...resourceFixtures.images[0], nodes: [
      { nodeId: 'node-amd64', platform: 'linux/amd64', digest: 'sha256:aaaa' },
      { nodeId: 'node-arm64', platform: 'linux/arm64', digest: 'sha256:bbbb' },
    ] } as never]
    const wrapper = await mountPage()
    const expander = () => wrapper.get('button.expand-btn')

    expect(expander().attributes('aria-expanded')).toBe('false')
    await expander().trigger('click')
    await flushPromises()
    expect(expander().attributes('aria-expanded')).toBe('true')
    expect(wrapper.get('.multiarch-row').text()).toContain('linux/arm64')
  })

  // QA-182: the expander counted node entries, so one platform at two digests read "+ 2 platforms".
  // It still opens for one platform, since the expansion is where each node's digest is read.
  it('names what an image\'s entries differ by: platforms, then digests', async () => {
    startTab = 'images'
    queryItems.images = [
      { ...resourceFixtures.images[0], imageRef: 'registry.example/one:1', nodes: [
        { nodeId: 'n1', platform: 'linux/amd64', digest: 'sha256:aaaa' },
        { nodeId: 'n1', platform: 'linux/amd64', digest: 'sha256:bbbb' },
      ] },
      { ...resourceFixtures.images[0], imageRef: 'registry.example/two:1', nodes: [
        { nodeId: 'n1', platform: 'linux/amd64', digest: 'sha256:aaaa' },
        { nodeId: 'n2', platform: 'linux/amd64', digest: 'sha256:aaaa' },
        { nodeId: 'n3', platform: 'linux/arm64', digest: 'sha256:cccc' },
      ] },
    ] as never
    const wrapper = await mountPage()

    expect(wrapper.findAll('button.expand-btn').map((button) => button.text())).toEqual([
      'registry.example/one:1 + 2 digests',
      'registry.example/two:1 + 2 platforms',
    ])
  })

  // QA-186: the Failure column printed the raw class with no hover; the prototype's chip carries the
  // registry's detail in its title.
  it('words the failure class and puts the registry\'s detail on hover', async () => {
    startTab = 'images'
    queryItems.images = [{ ...resourceFixtures.images[0], failureClass: 'no_credential', failureDetail: 'no credential for localhost:5055' }] as never
    const chip = (await mountPage()).get('td[data-label="Failure"] span')

    expect(chip.text()).toBe('No credential')
    expect(chip.attributes('title')).toBe('no credential for localhost:5055')
  })

  it('swaps the safe-to-remove chip for Check failed on the Images tab', async () => {
    startTab = 'images'
    queryItems.images = [...resourceFixtures.images, { ...resourceFixtures.images[0], imageRef: 'registry.example/broken:1', failureClass: 'auth' }]

    const chips = (await mountPage()).findAll('button.filter-chip')

    expect(chips).toHaveLength(1)
    expect(chips[0]!.text()).toContain('Check failed')
  })

  // QA-92: a chip that can only empty the tab is not offered. It stays while it is on, so a link
  // with ?failed=1 can still be switched off.
  it('hides Check failed when no check failed, unless the URL turned it on', async () => {
    startTab = 'images'
    queryItems.images = resourceFixtures.images

    expect((await mountPage()).findAll('button.filter-chip')).toHaveLength(0)

    const linked = await mountPage(false, '/resources/images?failed=1')
    const chip = linked.get('button.filter-chip')
    expect(chip.text()).toContain('Check failed')
    expect(chip.attributes('aria-pressed')).toBe('true')
  })

  // A decided "in use" blocks at the button, with its consumers in the tooltip: a preflight that
  // could only say no has nothing to review (layout.md § Alert dialogs). Any other reason belongs in
  // the preflight, where the operator reads the server's own words.
  it('blocks an in-use resource at the button and states other reasons in the preflight', async () => {
    startTab = 'networks'
    queryItems.networks = mixedNetworks
    sessionState.admin = true

    const wrapper = await mountPage(true)
    const cells = wrapper.findAll('tbody td.col-actions')

    expect(cells[0].find('button.iconact--danger').exists()).toBe(true)
    expect(cells[1].find('button.iconact--danger').exists()).toBe(false)
    expect(cells[1].findComponent({ name: 'BlockedBtn' }).props('reason')).toContain('web')
    expect(cells[2].find('button.iconact--danger').exists()).toBe(true)

    await cells[0].get('button.iconact--danger').trigger('click')
    await flushPromises()
    expect(verdictText()).toBe('')
    removalDialog(wrapper).vm.$emit('cancel')
    await flushPromises()

    await cells[2].get('button.iconact--danger').trigger('click')
    await flushPromises()
    expect(verdictText()).toContain('agent "agent-1" has no fresh, complete container inventory')
    expect(confirmButton().getAttribute('aria-disabled')).toBe('true')
  })

  // Every removal endpoint is admin-only, so a viewer is told that up front rather than after
  // walking a whole preflight into a 403.
  it('withholds the action from a viewer, naming the role as the reason', async () => {
    startTab = 'networks'
    queryItems.networks = mixedNetworks
    sessionState.admin = false

    const wrapper = await mountPage()
    const cells = wrapper.findAll('tbody td.col-actions')

    expect(cells.some((cell) => cell.find('button.iconact--danger').exists())).toBe(false)
    expect(cells[0].findComponent({ name: 'BlockedBtn' }).props('reason'))
      .toBe('Admin role required')
  })

  // QA-10: the server's "not removable" outranks the consumer answer. An unused predefined network
  // is not safe to remove, it is not removable at all, and a Remove that could only open a refusal
  // is not offered.
  it('reads not removable from the server, over the consumer answer', async () => {
    sessionState.admin = true
    startTab = 'networks'
    queryItems.networks = [{
      networkId: 'net-host',
      name: 'host',
      driver: 'host',
      scope: 'local',
      attachable: false,
      internal: false,
      ...safeConsumerBlock,
      removalEligible: false,
      removalBlockedReason: 'network "host" is predefined by Docker',
    }]

    const wrapper = await mountPage(true)

    const cell = wrapper.getComponent({ name: 'SafeToRemoveCell' })
    expect(cell.text()).toContain('Not removable')
    expect(cell.text()).not.toContain('Safe to remove')

    const actions = wrapper.get('tbody td.col-actions')
    expect(actions.find('button.iconact--danger').exists()).toBe(false)
    expect(actions.findComponent({ name: 'BlockedBtn' }).props('reason'))
      .toBe('network "host" is predefined by Docker')
  })

  it('leaves a not-removable resource out of the Safe to remove chip', async () => {
    startTab = 'networks'
    queryItems.networks = [
      { ...mixedNetworks[0], networkId: 'net-host', name: 'host', removalEligible: false, removalBlockedReason: 'predefined' },
      { ...mixedNetworks[0], networkId: 'net-free', name: 'free' },
    ]

    const wrapper = await mountPage(true)

    expect(wrapper.text()).toMatch(/Safe to remove\s*1/)
  })

  it('matches the canonical volume column order and reclaim rendering', async () => {
    startTab = 'volumes'
    queryItems.volumes = resourceFixtures.volumes

    const wrapper = await mountPage()
    const headers = wrapper.findAll('thead th').map((header) => header.text())

    // Volumes carry their own safety surface — Protected? and Reclaim candidate? — so the generic
    // "Safe to remove?" column is deliberately absent here (resources.md). So is
    // Scope: a volume is node-scoped by identity, (name, agent), which no column needs to repeat.
    expect(headers).toEqual([
      'Name', 'Driver', 'Mountpoint', 'Used by',
      'Last seen used', 'Protected?', 'Reclaim candidate?', 'Actions',
    ])

    // Canonical forms: a badge when true, an em dash when not — never plain Yes/No.
    expect(wrapper.get('tbody td[data-label="Reclaim candidate?"] .ubadge').text()).toBe('candidate')
    expect(wrapper.get('tbody td[data-label="Protected?"]').text()).toBe('—')
  })

  // Last seen used is an age, so it reads relative with the absolute form on hover, as the
  // console's other row times do; a volume never seen in use has no age to show.
  it('reads a volume\'s last use as an age', async () => {
    startTab = 'volumes'
    queryItems.volumes = [
      { ...resourceFixtures.volumes[0], volumeName: 'used', lastSeenUsedAt: '2026-01-02T00:00:00Z' },
      { ...resourceFixtures.volumes[0], volumeName: 'never', lastSeenUsedAt: null },
    ]

    const cells = (await mountPage()).findAll('tbody td[data-label="Last seen used"]')

    const time = cells[0]!.get('time')
    expect(time.attributes('datetime')).toBe('2026-01-02T00:00:00.000Z')
    expect(time.attributes('title')).toBeTruthy()
    expect(time.text()).toMatch(/ ago$/)
    expect(cells[1]!.text()).toBe('—')
  })

  it('renders the Protected chip with the globally-defined safety classes', async () => {
    startTab = 'volumes'
    queryItems.volumes = [{ ...resourceFixtures.volumes[0], protected: true }]

    // .safe/.safe.no live in web/src/styles/badges.css, not in a scoped block: a scoped style
    // cannot reach markup another component renders, so a chip relying on one would ship
    // unstyled. Asserting the class here is what keeps that wiring honest, since textContent
    // cannot see it.
    const chip = (await mountPage()).get('tbody td[data-label="Protected?"] span')
    expect(chip.classes()).toContain('safe')
    expect(chip.classes()).toContain('no')
    expect(chip.text()).toBe('Protected')
  })

  it('shows an explicit Unknown state on volumes, which have no safety column', async () => {
    startTab = 'volumes'
    queryItems.volumes = [{
      ...resourceFixtures.volumes[0],
      safeToRemove: 'unknown',
      unknownReason: 'the owning agent has no fresh, complete volume and container inventory',
    }]

    const cell = (await mountPage()).get('tbody td[data-label="Used by"]')
    expect(cell.text()).toContain('Unknown')
    expect(cell.get('.safe').classes()).toContain('unknown')
  })

  // Every tab states its item count, Images included, whichever tab is open.
  it('counts the images while another tab is open', async () => {
    startTab = 'volumes'
    queryItems.images = [{ imageRef: 'a:1', usedBy: [] }, { imageRef: 'b:1', usedBy: [] }]

    const imagesTab = (await mountPage()).findAll('button.tab').find((b) => b.text().includes('Images'))!
    expect(imagesTab.text()).toContain('2')
  })

  it('puts Used by before Labels on configs and secrets', async () => {
    for (const tab of ['configs', 'secrets'] as const) {
      startTab = tab
      queryItems[tab] = resourceFixtures[tab]

      const headers = (await mountPage()).findAll('thead th').map((header) => header.text())
      expect(headers).toEqual([
        'Name', 'Created', 'Used by services', 'Labels', 'Safe to remove?', 'Actions',
      ])
    }
  })

  // QA-40: a secret's labels are metadata like a config's, never its value. An empty column on every
  // secret read as "no labels" while the secret carried some.
  it('lists a secret\'s labels as a config\'s are, and a dash only when it has none', async () => {
    startTab = 'secrets'
    queryItems.secrets = [
      { ...resourceFixtures.secrets[0], secretId: 's-1', name: 'pg_password', labels: { 'com.docker.stack.namespace': 'core' } },
      { ...resourceFixtures.secrets[0], secretId: 's-2', name: 'smtp_password', labels: {} },
    ]

    const cells = (await mountPage()).findAll('tbody td[data-label="Labels"]')
    expect(cells.map((cell) => cell.text())).toEqual(['com.docker.stack.namespace=core', '—'])
  })

  // Created is a calendar date, stated in UTC as Settings → Agents' Enrolled is, not localized.
  it('prints configs and secrets Created as the UTC date', async () => {
    for (const tab of ['configs', 'secrets'] as const) {
      startTab = tab
      queryItems[tab] = [{ ...resourceFixtures[tab][0], createdAt: '2026-05-21T23:30:00Z' }]

      const cell = (await mountPage()).get('tbody td[data-label="Created"]')
      expect(cell.text()).toBe('2026-05-21')
    }
  })

  // sortResourceRows compares usedBy on array length rather than handing it to sortRows, which
  // stringifies. The shared helper happens to agree for this shape (String of an array of objects
  // grows monotonically with length), so this asserts the ordering contract rather than that one
  // branch — the explicit branch is what keeps the contract true if usedBy ever stringifies
  // differently.
  it('orders the Used by column by consumer count, both ways', async () => {
    startTab = 'networks'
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

    const wrapper = await mountPage()
    const usedByHeader = wrapper.findAll('thead th.sortable')
      .find((th) => th.text().includes('Used by'))!

    const counts = () => wrapper.findAll('tbody td[data-label="Used by"]').map((c) => c.text())

    await usedByHeader.get('button').trigger('click')
    expect(counts()).toEqual(['1', '2', '10'])

    await usedByHeader.get('button').trigger('click')
    expect(counts()).toEqual(['10', '2', '1'])
  })

  it('does not print a settled Used by count when the evidence is incomplete', async () => {
    startTab = 'networks'
    queryItems.networks = mixedNetworks

    const wrapper = await mountPage()
    const counts = wrapper.findAll('tbody td[data-label="Used by"]').map((c) => c.text())

    // safe → 0, in-use → 1, unknown → em dash rather than a zero that reads as decided.
    expect(counts).toEqual(['0', '1', '—'])
  })

  it('names the actual consumers of an in-use resource at the button, and opens no preflight', async () => {
    startTab = 'networks'
    queryItems.networks = [{
      networkId: 'net-busy',
      name: 'busy-net',
      driver: 'bridge',
      scope: 'local',
      attachable: true,
      internal: false,
      usedBy: [
        { type: 'container', id: 'c1', name: 'web' },
        { type: 'container', id: 'c2', name: 'api' },
        { type: 'container', id: 'c3', name: 'db' },
      ],
      safeToRemove: 'in-use',
      unknownReason: null,
      removalEligible: true,
      removalBlockedReason: null,
    }]

    const wrapper = await mountPage()
    const cell = wrapper.get('tbody td.col-actions')

    expect(cell.find('button.iconact--danger').exists()).toBe(false)
    const reason = cell.findComponent({ name: 'BlockedBtn' }).props('reason') as string
    expect(reason).toContain('web')
    expect(reason).toContain('api')
    expect(reason).toContain('db')
    expect(removalDialog(wrapper).props('open')).toBe(false)
  })
})

describe('ResourcesPage resource panel', () => {
  beforeEach(() => {
    panelMocks.openRuntimePanel.mockClear()
  })

  function openedResource() {
    const calls = panelMocks.openRuntimePanel.mock.calls
    const target = calls[calls.length - 1]?.[0] as RuntimePanelTarget | undefined

    return target?.kind === 'resource' ? target : undefined
  }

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

  function actionButton(wrapper: VueWrapper, label: string) {
    return wrapper.findAll('td.col-actions button')
      .find((button) => button.attributes('aria-label') === label)!
  }

  // Inspect and Show consumers ask about the same object and neither mutates it, so both open the
  // one runtime panel — on the tab that answers the question the operator clicked.
  it.each([
    ['Inspect', 'inspect'],
    ['Show consumers', 'consumers'],
  ])('opens the panel from %s on its own tab', async (label, mode) => {
    startTab = 'networks'
    queryItems.networks = [usedNetwork]

    const wrapper = await mountPage()
    await actionButton(wrapper, label).trigger('click')

    const opened = openedResource()
    expect(opened?.tab).toBe(mode)
    expect(opened?.resourceKind).toBe('network')

    const target = opened!.resource
    expect(target.kind).toBe('network')
    expect(target.id).toBe('net-used')
    // The consumer list is the row's own, not a second derivation that could disagree with it.
    expect(target.consumers).toHaveLength(2)
  })

  it('carries the node a volume lives on, which its name alone does not identify', async () => {
    startTab = 'volumes'
    queryItems.volumes = [{
      volumeName: 'data',
      agentId: 'agent-1',
      driver: 'local',
      usedBy: [],
      safeToRemove: 'safe',
      unknownReason: null,
      removalEligible: true,
      removalBlockedReason: null,
    }]

    const wrapper = await mountPage()
    await actionButton(wrapper, 'Inspect').trigger('click')

    expect(openedResource()?.resource.agentId).toBe('agent-1')
  })

  it('opens nothing until an action asks for it', async () => {
    startTab = 'networks'
    queryItems.networks = [usedNetwork]

    await mountPage()

    expect(panelMocks.openRuntimePanel).not.toHaveBeenCalled()
  })
})

describe('ResourcesPage removal preflight', () => {
  it('opens the destructive preflight, and removes nothing on open', async () => {
    startTab = 'networks'
    queryItems.networks = mixedNetworks

    const wrapper = await mountPage(true)
    await wrapper.findAll('tbody td.col-actions')[0]
      .get('button.iconact--danger').trigger('click')
    await flushPromises()

    expect(removalDialog(wrapper).props('open')).toBe(true)
    expect(document.querySelector('.modal')?.getAttribute('data-variant')).toBe('preflight')
    expect(modalText()).toContain('Remove network “safe-net”?')
    expect(modalText()).toContain('no active consumers')
    expect(deleteNetwork).not.toHaveBeenCalled()
  })

  // A local network exists on one node and an overlay exists on all of them. The operator cannot
  // tell those apart from the name, so the preflight says which it is.
  it('distinguishes cluster-scoped from node-scoped removal', async () => {
    startTab = 'networks'
    queryItems.networks = [
      { ...mixedNetworks[0], networkId: 'net-overlay', name: 'overlay-net', driver: 'overlay', scope: 'swarm' },
    ]

    let wrapper = await mountPage(true)
    await wrapper.get('tbody td.col-actions button.iconact--danger').trigger('click')
    await flushPromises()
    expect(document.querySelector('.md-note')?.textContent).toContain('Cluster-scoped')
    wrapper.unmount()

    queryItems.networks = [mixedNetworks[0]]
    wrapper = await mountPage(true)
    await wrapper.get('tbody td.col-actions button.iconact--danger').trigger('click')
    await flushPromises()
    expect(document.querySelector('.md-note')?.textContent).toContain('Node-scoped')
  })

  // The protect label does not hide the action: it blocks inside the preflight, where an admin can
  // read what they would be overriding before deciding.
  it('offers the audited override for a protected resource, to admins only', async () => {
    startTab = 'networks'
    queryItems.networks = [{
      ...mixedNetworks[0],
      networkId: 'net-protected',
      name: 'protected-net',
      labels: { 'runhold.prune.protect': 'true' },
    }]

    sessionState.admin = true

    let wrapper = await mountPage(true)
    await wrapper.get('tbody td.col-actions button.iconact--danger').trigger('click')
    await flushPromises()

    expect(verdictText()).toContain('runhold.prune.protect')
    expect(confirmButton().getAttribute('aria-disabled')).toBe('true')
    document.querySelector<HTMLInputElement>('.pf-override input')!.click()
    await flushPromises()
    expect(confirmButton().getAttribute('aria-disabled')).toBeNull()
    wrapper.unmount()

    // A viewer cannot remove anything, so there is no preflight to offer an override in.
    sessionState.admin = false

    wrapper = await mountPage()

    expect(wrapper.find('tbody td.col-actions button.iconact--danger').exists()).toBe(false)
  })

  it('removes only on confirm, passing the override the operator chose', async () => {
    startTab = 'networks'
    // Protected: the only kind of row whose preflight can produce an override at all.
    queryItems.networks = [{
      ...mixedNetworks[0],
      labels: { 'runhold.prune.protect': 'true' },
    }]

    const wrapper = await mountPage()
    await wrapper.get('tbody td.col-actions button.iconact--danger').trigger('click')

    await removalDialog(wrapper).vm.$emit('confirm', true)
    await flushPromises()

    expect(deleteNetwork).toHaveBeenCalledWith('net-safe', true)
  })

  // Unknown safety is a hard block that is never overridable, protected or not: a switch meant for
  // the label must not enable a removal the server already refuses for another reason. A decided
  // "in use" and a removal the server does not support never open the preflight at all.
  it.each([
    ['unknown', { safeToRemove: 'unknown', unknownReason: 'agent "agent-1" has no fresh, complete container inventory' }],
  ])('offers no override on a protected resource whose safety is %s', async (_, block) => {
    vi.mocked(deleteNetwork).mockClear()
    startTab = 'networks'
    sessionState.admin = true
    queryItems.networks = [{
      ...mixedNetworks[0],
      labels: { 'runhold.prune.protect': 'true' },
      ...block,
    }]

    const wrapper = await mountPage(true)
    await wrapper.get('tbody td.col-actions button.iconact--danger').trigger('click')
    await flushPromises()

    expect(document.querySelector('.pf-override')).toBeNull()
    expect(confirmButton().getAttribute('aria-disabled')).toBe('true')
    confirmButton().click()
    await flushPromises()
    expect(deleteNetwork).not.toHaveBeenCalled()
  })

  it('offers no removal at all on a protected resource the server will not remove', async () => {
    startTab = 'networks'
    sessionState.admin = true
    queryItems.networks = [{
      ...mixedNetworks[0],
      labels: { 'runhold.prune.protect': 'true' },
      removalEligible: false,
      removalBlockedReason: 'Network driver "weave" is not one Runhold supports removing',
    }]

    const wrapper = await mountPage(true)

    expect(wrapper.find('tbody td.col-actions button.iconact--danger').exists()).toBe(false)
    expect(wrapper.get('tbody td.col-actions').findComponent({ name: 'BlockedBtn' }).props('reason'))
      .toBe('Network driver "weave" is not one Runhold supports removing')
  })

  it('offers no removal at all on a protected resource that is in use', async () => {
    startTab = 'networks'
    sessionState.admin = true
    queryItems.networks = [{ ...mixedNetworks[1], labels: { 'runhold.prune.protect': 'true' } }]

    const wrapper = await mountPage()
    const cell = wrapper.get('tbody td.col-actions')

    expect(cell.find('button.iconact--danger').exists()).toBe(false)
    expect(cell.findComponent({ name: 'BlockedBtn' }).props('reason')).toContain('web')
  })

  // A volume name means nothing without its node, so the removal call has to carry the agent.
  it('sends the owning agent when removing a volume', async () => {
    startTab = 'volumes'
    queryItems.volumes = [{
      volumeName: 'data',
      agentId: 'agent-1',
      driver: 'local',
      scope: 'local',
      mountPoint: '/var/lib/docker/volumes/data/_data',
      createdAt: '2026-01-01T00:00:00Z',
      lastSeenUsedAt: '2026-01-02T00:00:00Z',
      protected: false,
      reclaimCandidate: false,
      ...safeConsumerBlock,
    }]

    const wrapper = await mountPage(true)
    await wrapper.get('tbody td.col-actions button.iconact--danger').trigger('click')
    await flushPromises()

    // "Last seen used" is the decisive fact for a volume removal, so it has to reach the preflight.
    expect(modalText()).toContain('Last seen used')
    expect(modalText()).toContain('Any data the volume holds is destroyed with it.')

    await removalDialog(wrapper).vm.$emit('confirm', false)
    await flushPromises()

    expect(deleteVolume).toHaveBeenCalledWith('data', 'agent-1', false)
  })
})

// The Images tab answers two separate questions per reference: whether the tag it runs has moved
// (Update state) and whether a different version exists (Release). They are different columns
// because one offers an action Runhold can perform and the other reports an IaC change.
describe('ResourcesPage image release and size columns', () => {
  const imageRows = [
    {
      imageRef: 'registry.example/app:1.2.3',
      registry: 'registry.example',
      updateState: 'current',
      sizeBytes: 42_000_000,
      release: { status: 'major-available', runningTag: '1.2.3', candidates: [] },
      usedByServices: [],
      usedByContainers: [],
      usedBy: [],
    },
    {
      imageRef: 'registry.example/other:2.0.0',
      registry: 'registry.example',
      updateState: 'current',
      release: { status: 'none', runningTag: '2.0.0', candidates: [] },
      usedByServices: [],
      usedByContainers: [],
      usedBy: [],
    },
  ]

  beforeEach(() => {
    startTab = 'images'
    queryItems.images = imageRows
  })

  it('places Release after Update state and Size beside it', async () => {
    const headers = (await mountPage()).findAll('thead th').map((header) => header.text())

    expect(headers.slice(0, 5)).toEqual([
      'Reference', 'Registry', 'Update state', 'Release', 'Size',
    ])
  })

  it('names the release state in a violet pill only when a newer version exists', async () => {
    const wrapper = await mountPage()
    const cells = wrapper.findAll('tbody td[data-label="Release"]')

    expect(cells[0]!.get('span.pill').classes()).toContain('release')
    expect(cells[0]!.text()).toBe('Major')

    // Nothing newer is still an answer, but it is not release *awareness* — no violet.
    expect(cells[1]!.get('span.pill').classes()).toContain('neutral')
    expect(cells[1]!.text()).toBe('Current')
  })

  // The pill names the newer version after its label, in the tab's short wording: the column header
  // already says Release, so the kind alone names the state.
  it('names the newer version in the pill, and a failed check briefly', async () => {
    queryItems.images = [
      { ...imageRows[0], release: { status: 'major-available', runningTag: '16.2', latestMajor: '17.0', candidates: [] } },
      { ...imageRows[1], release: { status: 'check-failed', runningTag: '2.0.0', candidates: [] } },
    ]

    const cells = (await mountPage()).findAll('tbody td[data-label="Release"]').map((cell) => cell.text())

    expect(cells).toEqual(['Major · 17.0', 'Check failed'])
  })

  // Absent is "nothing has sized this", which a 0 B would misreport as an empty image.
  it('formats a known size and leaves an unknown one blank', async () => {
    const sizes = (await mountPage()).findAll('tbody td[data-label="Size"]').map((cell) => cell.text())

    expect(sizes).toEqual(['42.0 MB', '—'])
  })

  it('sorts by size numerically rather than by the rendered text', async () => {
    // Lexically "1000000000" sorts before "900000000"; numerically it does not. The column has to
    // order by size, not by the digits of one.
    queryItems.images = [
      { ...imageRows[0], imageRef: 'a:1', sizeBytes: 1_000_000_000 },
      { ...imageRows[0], imageRef: 'b:1', sizeBytes: 900_000_000 },
    ]

    const wrapper = await mountPage()
    const sizeHeader = wrapper.findAll('thead th.sortable')
      .find((header) => header.text() === 'Size')!

    await sizeHeader.get('button').trigger('click')

    expect(wrapper.findAll('tbody td[data-label="Size"]').map((cell) => cell.text()))
      .toEqual(['900.0 MB', '1.0 GB'])
  })

  // A digest is a hash with no meaningful order; every other column but Actions sorts.
  it('sorts every column but the two digests and Actions', async () => {
    const sortable = (await mountPage()).findAll('thead th.sortable').map((header) => header.text())

    expect(sortable).toEqual([
      'Reference', 'Registry', 'Update state', 'Release', 'Size', 'Failure', 'Policy source',
      'Last checked', 'Used by',
    ])
  })

  // Used by counts the named consumer list, one entry per workload. The ID arrays still list a task
  // container the server folded into its service, so counting them would count one workload twice.
  it('sorts Used by on the count of named consumers', async () => {
    queryItems.images = [
      {
        ...imageRows[0],
        imageRef: 'a:1',
        usedByServices: ['s1', 's2'],
        usedByContainers: ['c1'],
        usedBy: [
          { type: 'service', id: 's1', name: 'api' },
          { type: 'service', id: 's2', name: 'worker' },
          { type: 'container', id: 'c1', name: 'cron' },
        ],
      },
      {
        ...imageRows[0],
        imageRef: 'b:1',
        usedByServices: ['s3'],
        usedByContainers: ['c2', 'c3'],
        usedBy: [{ type: 'service', id: 's3', name: 'web' }],
      },
    ]

    const wrapper = await mountPage()
    const usedByHeader = wrapper.findAll('thead th.sortable')
      .find((header) => header.text() === 'Used by')!

    await usedByHeader.get('button').trigger('click')

    expect(wrapper.findAll('tbody td[data-label="Used by"]').map((cell) => cell.text())).toEqual(['1', '3'])
  })

  it('sorts by release state', async () => {
    // Reversed on purpose: an unsorted list that already reads sorted proves nothing.
    queryItems.images = [imageRows[1]!, imageRows[0]!]

    const wrapper = await mountPage()
    const releaseHeader = wrapper.findAll('thead th.sortable')
      .find((header) => header.text() === 'Release')!

    await releaseHeader.get('button').trigger('click')

    expect(wrapper.findAll('tbody td[data-label="Release"]').map((cell) => cell.text()))
      .toEqual(['Major', 'Current'])
  })
})

// The tables are lists, so they answer j/k (docs/features/ui/keyboard-shortcuts.md) — but a resource
// has no detail page, so Enter opens nothing except the multi-arch expansion an image row carries.
// The Images tab is the one place the console holds registry evidence, and the one place a check
// can fail. Both facts have to be visible without reading every row.
describe('ResourcesPage image check evidence', () => {
  const checked = vi.mocked(checkImage)

  // Only the fields the page reads; the rest of ImageCheckResult says nothing about this contract.
  function checkResult(imageRef: string, failureClass?: string) {
    return {
      serviceId: 'svc-1',
      serviceName: 'app',
      imageRef,
      updateState: failureClass ? 'auth-failed' : 'current',
      policySource: 'default',
      ...(failureClass ? { failureClass, failureDetail: 'registry authentication failed' } : {}),
    } as Awaited<ReturnType<typeof checkImage>>[number]
  }

  const imageRows = [
    {
      imageRef: 'registry.example/same:1.0.0',
      registry: 'registry.example',
      updateState: 'current',
      runningDigest: 'sha256:aaaaaaaaaaaa',
      remoteDigest: 'sha256:aaaaaaaaaaaa',
      lastCheckAt: '2026-09-01T10:00:00Z',
      lastSuccessAt: '2026-09-01T10:00:00Z',
      usedByServices: [],
      usedByContainers: [],
      usedBy: [],
    },
    {
      imageRef: 'registry.example/moved:1.0.0',
      registry: 'registry.example',
      updateState: 'update-available',
      runningDigest: 'sha256:aaaaaaaaaaaa',
      remoteDigest: 'sha256:bbbbbbbbbbbb',
      lastCheckAt: '2026-09-01T10:00:00Z',
      lastSuccessAt: '2026-09-01T10:00:00Z',
      usedByServices: [],
      usedByContainers: [],
      usedBy: [],
    },
    {
      imageRef: 'registry.example/blind:1.0.0',
      registry: 'registry.example',
      updateState: 'auth-failed',
      runningDigest: 'sha256:aaaaaaaaaaaa',
      failureClass: 'auth',
      failureDetail: 'registry authentication failed',
      lastCheckAt: '2026-09-01T10:00:00Z',
      usedByServices: [],
      usedByContainers: [],
      usedBy: [],
    },
  ]

  beforeEach(() => {
    startTab = 'images'
    queryItems.images = imageRows
    checked.mockReset()
  })

  // The digest column holds the running digest above the registry's answer.
  const RUNNING = 'tbody td[data-label="Running / remote digest"] .dgs > span:nth-child(1)'
  const REMOTE = 'tbody td[data-label="Running / remote digest"] .dgs > span:nth-child(2)'

  // Each row's first action: the others open its panel.
  const recheckButtons = (wrapper: VueWrapper) => wrapper.findAll('td.col-actions').map(cell => cell.get('button'))

  it('reads a matching remote digest as same and a differing one as a digest', async () => {
    const cells = (await mountPage()).findAll(REMOTE)

    expect(cells[0]!.text()).toBe('same')
    expect(cells[0]!.classes()).not.toContain('diff')
    expect(cells[1]!.text()).toBe('bbbbbbbbbbbb')
    expect(cells[1]!.classes()).toContain('diff')
  })

  // A service runs the index digest Swarm resolved, and the check answers the platform manifest
  // beside it. That is the image the tag names, as the controller's verdict reads it: not warned.
  it('reads a running digest that matches the index as same', async () => {
    queryItems.images = [{
      ...imageRows[0]!,
      runningDigest: 'repo.example/same@sha256:cccccccccccc',
      remoteDigest: 'sha256:dddddddddddd',
      indexDigest: 'sha256:cccccccccccc',
    }]

    const cell = (await mountPage()).get(REMOTE)

    expect(cell.text()).toBe('same')
    expect(cell.classes()).not.toContain('diff')
  })

  it('still warns when the running digest matches neither the platform nor the index', async () => {
    queryItems.images = [{
      ...imageRows[1]!,
      runningDigest: 'sha256:eeeeeeeeeeee',
      remoteDigest: 'sha256:dddddddddddd',
      indexDigest: 'sha256:cccccccccccc',
    }]

    const cell = (await mountPage()).get(REMOTE)

    expect(cell.text()).toBe('dddddddddddd')
    expect(cell.classes()).toContain('diff')
  })

  // QA-172 (Q-1): with no running digest nothing was compared, so the remote digest is not a
  // differing one a refresh would move to.
  it('does not warn when the running digest is unknown', async () => {
    queryItems.images = [{
      ...imageRows[1]!,
      updateState: 'unknown',
      runningDigest: undefined,
      remoteDigest: 'sha256:dddddddddddd',
    }]

    const cell = (await mountPage()).get(REMOTE)

    expect(cell.text()).toBe('dddddddddddd')
    expect(cell.classes()).not.toContain('diff')
    expect(cell.attributes('title')).toContain('nothing was compared')
  })

  // The short form every digest surface uses, head and tail, so a hash reads the same everywhere; the
  // column drops the algorithm prefix to hold each digest on one line, and the title keeps it whole.
  it('abbreviates a full digest as head…tail for both digests', async () => {
    const running = `sha256:${'1'.repeat(60)}abcd`
    const remote = `sha256:${'2'.repeat(60)}ef01`
    queryItems.images = [{ ...imageRows[1]!, runningDigest: running, remoteDigest: remote }]

    const wrapper = await mountPage()

    expect(wrapper.get(RUNNING).text()).toBe('111111111…abcd')
    expect(wrapper.get(RUNNING).attributes('title')).toContain(running)
    expect(wrapper.get(REMOTE).text()).toBe('222222222…ef01')
    expect(wrapper.get(REMOTE).attributes('title')).toContain(remote)
  })

  // Machine values read as machine values: the running digest is set like the remote one, and the
  // registry in the same mono caption.
  it('sets the registry and both digests as machine values', async () => {
    const wrapper = await mountPage()

    expect(wrapper.get('tbody td[data-label="Registry"]').classes()).toContain('reg')
    expect(wrapper.get(RUNNING).classes()).toContain('dg')
  })

  // An absent answer must never read as "same": nobody knows what the registry holds.
  it('reads an absent remote digest as absent, with the reason', async () => {
    const cell = (await mountPage()).findAll(REMOTE)[2]!

    expect(cell.text()).toBe('—')
    expect(cell.classes()).toContain('none')
    expect(cell.attributes('title')).toContain('registry authentication failed')
  })

  // QA-95: an image the policy never checked says why, not a bare "not resolved".
  it("reads an unchecked remote digest's reason in its tooltip when there is no failure", async () => {
    queryItems.images = [{
      ...imageRows[2]!, failureClass: undefined, failureDetail: undefined, updateState: 'unknown',
      reason: 'pinned by policy', lastCheckAt: null,
    }]

    const cell = (await mountPage()).get(REMOTE)

    expect(cell.text()).toBe('—')
    expect(cell.attributes('title')).toContain('pinned by policy')
  })

  // An age, as every row time is: prefixed "failed" when the last check failed, and "not checked"
  // when no check has happened at all.
  it('reads the last check as an age, failed or not checked', async () => {
    queryItems.images = [...imageRows, { ...imageRows[0]!, imageRef: 'registry.example/new:1.0.0', lastCheckAt: null }]

    const cells = (await mountPage()).findAll('tbody td[data-label="Last checked"] .lc')

    expect(cells[0]!.find('time').attributes('datetime')).toBe('2026-09-01T10:00:00.000Z')
    expect(cells[2]!.text()).toMatch(/^failed /)
    expect(cells[2]!.find('time').exists()).toBe(true)
    expect(cells[3]!.text()).toBe('not checked')
    expect(cells[3]!.classes()).toContain('none')
  })

  it('tones the last-checked time by the last check outcome, not by whether one ever succeeded', async () => {
    const cells = (await mountPage()).findAll('tbody td[data-label="Last checked"] .lc')

    expect(cells[0]!.classes()).not.toContain('fail')
    expect(cells[2]!.classes()).toContain('fail')
  })

  it('narrows to the rows whose check failed', async () => {
    const wrapper = await mountPage()
    const chip = wrapper.findAll('button.filter-chip')[0]!

    expect(chip.text()).toContain('1')

    await chip.trigger('click')

    const rows = wrapper.findAll('tbody > tr > th.rowhead').map((cell) => cell.text())
    expect(rows).toEqual(['registry.example/blind:1.0.0'])
  })

  it('shows check progress on the button and settles on done', async () => {
    // Held open on purpose: a check that resolves in the same tick never renders its running state,
    // which is the state this test exists to pin.
    let finish: (results: unknown[]) => void = () => {}
    checked.mockReturnValue(new Promise((resolve) => { finish = resolve as typeof finish }))

    const wrapper = await mountPage()

    await wrapper.findAll('td.col-actions button')[0]!.trigger('click')
    await nextTick()

    expect(wrapper.findAll('td.col-actions button')[0]!.classes()).toContain('is-running')

    finish([checkResult('registry.example/same:1.0.0')])
    await flushPromises()

    expect(wrapper.findAll('td.col-actions button')[0]!.classes()).toContain('is-done')
  })

  // A failed check returns to idle rather than to a dead button: the reason is in the toast and in
  // the row, and the next move is to try again.
  it('returns the button to idle when the check fails', async () => {
    checked.mockResolvedValue([checkResult('registry.example/blind:1.0.0', 'auth')])

    const wrapper = await mountPage()
    await recheckButtons(wrapper)[2]!.trigger('click')
    await flushPromises()

    expect(checked).toHaveBeenCalledExactlyOnceWith('registry.example/blind:1.0.0')
    const settled = recheckButtons(wrapper)[2]!
    expect(settled.classes()).not.toContain('is-running')
    expect(settled.classes()).not.toContain('is-done')
    expect(settled.attributes('disabled')).toBeUndefined()
  })

  // Only the hover holds the registry's own words elsewhere, and a toast has none.
  it.each([
    ['en', 'registry authentication failed — Runhold can\'t see whether an update exists.'],
    ['it', 'Autenticazione non riuscita (registry authentication failed) — Runhold non può sapere se esiste un aggiornamento.'],
  ] as const)('says in the failure toast what the registry answered: %s', async (locale, description) => {
    const error = vi.spyOn(sonner, 'error')
    checked.mockResolvedValue([checkResult('registry.example/blind:1.0.0', 'auth')])

    const wrapper = await mountPageIn(locale, '/resources/images')
    await recheckButtons(wrapper)[2]!.trigger('click')
    await flushPromises()

    expect(error).toHaveBeenCalledExactlyOnceWith(expect.any(String), expect.objectContaining({ description }))
    error.mockRestore()
  })
})

describe('ResourcesPage keyboard list navigation', () => {
  it('walks the rows of the tab that is showing', async () => {
    startTab = 'volumes'
    queryItems.volumes = resourceFixtures.volumes

    const wrapper = await mountPage(true)
    await flushPromises()

    const { moveFocus } = useShortcutContext()

    expect(moveFocus(1)).toBe(true)
    await nextTick()
    await nextTick()

    expect(document.activeElement?.getAttribute('data-shortcut-row')).toBe('volume-a')

    wrapper.unmount()
  })

  // A tab switch replaces the rows entirely: a focus carried across would name a row from the table
  // the operator has left.
  it('drops the focused row when the tab changes', async () => {
    startTab = 'volumes'
    // The second row of each tab shares an id, so a focus carried across would land on it.
    queryItems.volumes = [
      makeVolume({ volumeName: 'vol-a', ...safeConsumerBlock, lastSeenUsedAt: null, reclaimCandidate: true }),
      makeVolume({ volumeName: 'shared', ...safeConsumerBlock, lastSeenUsedAt: null, reclaimCandidate: true }),
    ]
    queryItems.networks = [
      makeNetwork({ networkId: 'net-a', name: 'net-a', ...safeConsumerBlock }),
      makeNetwork({ networkId: 'shared', name: 'shared-net', ...safeConsumerBlock }),
    ]

    const wrapper = await mountPage(true)
    await flushPromises()

    useShortcutContext().moveFocus(1)
    useShortcutContext().moveFocus(1)
    await nextTick()
    expect(wrapper.findAll('tbody tr').map((row) => row.attributes('tabindex'))).toEqual(['-1', '0'])

    await router.push('/resources/networks')
    await flushPromises()

    expect(wrapper.findAll('tbody > tr > th.rowhead').map((cell) => cell.text())).toEqual(['net-a', 'shared-net'])
    expect(wrapper.findAll('tbody tr').map((row) => row.attributes('tabindex'))).toEqual(['0', '-1'])

    wrapper.unmount()
  })

  // QA-115: the ? overlay lists Enter only where it does something. Volumes opens nothing; Images
  // expands the focused row, and says so.
  it('describes Enter to the overlay by tab', async () => {
    startTab = 'volumes'
    queryItems.volumes = resourceFixtures.volumes
    const wrapper = await mountPage(true)
    await flushPromises()

    expect(useShortcutContext().activeContext()).toMatchObject({ hasListNav: true, openLabel: null })

    await router.push('/resources/images')
    await flushPromises()

    expect(useShortcutContext().activeContext().openLabel).toBe('expand')

    wrapper.unmount()
  })

  it('declines Enter on a tab whose rows open nothing, and expands an image row', async () => {
    startTab = 'volumes'
    queryItems.volumes = resourceFixtures.volumes

    const volumesPage = await mountPage(true)
    await flushPromises()

    const { moveFocus, openFocused } = useShortcutContext()
    moveFocus(1)

    // Declined, so the keyboard map leaves Enter to the browser rather than consuming it.
    expect(openFocused()).toBe(false)

    volumesPage.unmount()
    __resetShortcutContext()

    startTab = 'images'
    queryItems.images = [{
      imageRef: 'registry.example/app:latest',
      nodes: [{ nodeId: 'n1' }, { nodeId: 'n2' }],
      usedBy: [],
    }]

    const imagesPage = await mountPage(true)
    await flushPromises()

    const images = useShortcutContext()
    images.moveFocus(1)

    expect(images.openFocused()).toBe(true)
    await flushPromises()

    // The expansion row an image carries is the one thing a resource row opens.
    expect(imagesPage.find('tr.multiarch-row').exists()).toBe(true)

    imagesPage.unmount()
  })
})

// An empty tab is only "filtered to nothing" when something narrows it. With no filter set there is
// nothing to clear, so the Clear filters CTA would be a button that does nothing.
describe('ResourcesPage empty state', () => {
  it('says the tab has nothing reported, with no Clear filters, when nothing is filtered', async () => {
    startTab = 'networks'

    const empty = (await mountPage()).getComponent(EmptyState)

    expect(empty.props('heading')).toBe('No networks reported.')
    expect(empty.props('ctaLabel')).toBeUndefined()
  })

  it('offers Clear filters once a filter narrows the tab to nothing', async () => {
    startTab = 'networks'
    queryItems.networks = resourceFixtures.networks

    const wrapper = await mountPage()
    wrapper.getComponent(SearchInput).vm.$emit('update:modelValue', 'no-such-network')
    await nextTick()

    const empty = wrapper.getComponent(EmptyState)
    expect(empty.props('heading')).toBe('No networks match this filter.')
    expect(empty.props('ctaLabel')).toBe('Clear filters')
  })

  // The search matches on the trimmed query, so whitespace alone narrows nothing.
  it('treats a whitespace-only search as no filter', async () => {
    startTab = 'networks'

    const wrapper = await mountPage()
    wrapper.getComponent(SearchInput).vm.$emit('update:modelValue', '   ')
    await nextTick()

    const empty = wrapper.getComponent(EmptyState)
    expect(empty.props('heading')).toBe('No networks reported.')
    expect(empty.props('ctaLabel')).toBeUndefined()
  })

  // Search is not the only narrowing on Images: a link can arrive with Check failed on and no failed
  // check, which empties the tab on its own. That must read as filtered, not as a table with no
  // rows, and Clear filters must bring the rows back.
  it('offers Clear filters when Check failed alone empties the Images tab', async () => {
    startTab = 'images'
    queryItems.images = resourceFixtures.images

    const wrapper = await mountPage(false, '/resources/images?failed=1')

    const empty = wrapper.getComponent(EmptyState)
    expect(empty.props('heading')).toBe('No items match this filter.')
    expect(empty.props('ctaLabel')).toBe('Clear filters')

    empty.vm.$emit('cta')
    await nextTick()

    expect(wrapper.findComponent(EmptyState).exists()).toBe(false)
    expect(wrapper.findAll('tbody > tr > th.rowhead').map((cell) => cell.text()))
      .toEqual(['registry.example/app:latest'])
  })
})

// Search, the chips and the column sort live in the URL (navigation.md); the tab stays the path.
describe('ResourcesPage URL state', () => {
  const networks = [
    { networkId: 'net-c', name: 'charlie', driver: 'overlay', scope: 'swarm', attachable: false, internal: false, ...safeConsumerBlock },
    { networkId: 'net-a', name: 'alpha', driver: 'bridge', scope: 'local', attachable: true, internal: false, ...safeConsumerBlock },
    { networkId: 'net-b', name: 'bravo', driver: 'bridge', scope: 'local', attachable: true, internal: false, ...safeConsumerBlock, safeToRemove: 'in-use' },
  ]

  function rowNames(wrapper: VueWrapper) {
    return wrapper.findAll('tbody > tr > th.rowhead').map((cell) => cell.text())
  }

  beforeEach(() => {
    queryItems.networks = networks
    queryItems.volumes = resourceFixtures.volumes
  })

  it('restores the search, a chip and the sort from the URL', async () => {
    const wrapper = await mountPage(false, '/resources/networks?q=a&safe=1&sort=name&dir=desc')
    await flushPromises()

    expect(wrapper.getComponent(SearchInput).props('modelValue')).toBe('a')
    expect(rowNames(wrapper)).toEqual(['charlie', 'alpha'])
    expect(wrapper.get('thead th.sortable').attributes('aria-sort')).toBe('descending')
  })

  it.each([
    ['a key this tab has no column for', '/resources/networks?sort=sizeBytes&dir=asc'],
    ['a direction it does not know', '/resources/networks?sort=name&dir=up'],
    ['only one half of the pair', '/resources/networks?sort=name'],
  ])('leaves the table unsorted for %s', async (_case, url) => {
    const wrapper = await mountPage(false, url)
    await flushPromises()

    expect(rowNames(wrapper)).toEqual(['charlie', 'alpha', 'bravo'])
    expect(wrapper.findAll('thead th.sortable').map((th) => th.attributes('aria-sort')))
      .toEqual(['none', 'none', 'none'])
  })

  // The app never writes these — a tab switch resets every key — but a hand-edited URL can. A chip
  // the tab never shows must not leave a filter that narrows nothing and still offers Clear filters.
  it.each([
    ['Safe to remove on Images', '/resources/images?safe=1', 'images'],
    ['Check failed on Networks', '/resources/networks?failed=1', 'networks'],
  ])('drops %s from the URL it arrived with', async (_case, url, tab) => {
    queryItems.images = resourceFixtures.images
    const wrapper = await mountPage(false, url)
    await flushPromises()

    expect(urlOf(router)).toBe(`/resources/${tab}`)
    expect(wrapper.find('.fb-clear').exists()).toBe(false)
  })

  // A reconcile runs before the page's own tab watcher, so the chips are vetted against the tab the
  // link names, not the one the page was showing.
  it('vets the chips against the tab a link moves to', async () => {
    queryItems.images = resourceFixtures.images
    await mountPage(false, '/resources/networks?safe=1')
    await flushPromises()
    expect(urlOf(router)).toBe('/resources/networks?safe=1')

    await router.push('/resources/images?safe=1&failed=1')
    await flushPromises()
    expect(urlOf(router)).toBe('/resources/images?failed=1')

    await router.push('/resources/volumes?safe=1&failed=1')
    await flushPromises()
    expect(urlOf(router)).toBe('/resources/volumes?safe=1')
  })

  // A path naming no tab is a stale or mistyped link: the page shows Networks and the URL says so
  // (QA-49), so the link an operator copies next names what they are looking at.
  it('replaces a path naming no tab with the tab it shows', async () => {
    const wrapper = await mountPage(false, '/resources/widgets')
    await flushPromises()

    expect(urlOf(router)).toBe('/resources/networks')
    expect(wrapper.get('button.tab.active').text()).toContain('Networks')
  })

  it('leaves the bare resources path alone', async () => {
    await mountPage(false, '/resources')
    await flushPromises()

    expect(urlOf(router)).toBe('/resources')
  })

  it('keeps a chip on the tab that shows it', async () => {
    queryItems.images = resourceFixtures.images
    await mountPage(false, '/resources/images?failed=1')
    await flushPromises()

    expect(urlOf(router)).toBe('/resources/images?failed=1')
  })

  it('writes a column sort back to the URL as one pair', async () => {
    startTab = 'networks'
    const wrapper = await mountPage()
    await flushPromises()

    await wrapper.get('thead th.sortable button').trigger('click')
    await flushPromises()
    expect(urlOf(router)).toBe('/resources/networks?sort=name&dir=asc')

    await wrapper.get('thead th.sortable button').trigger('click')
    await wrapper.get('thead th.sortable button').trigger('click')
    await flushPromises()
    expect(urlOf(router)).toBe('/resources/networks')
  })

  it('resets the search, the chips and the sort on a tab switch', async () => {
    const wrapper = await mountPage(false, '/resources/networks?q=a&safe=1&sort=name&dir=desc')
    await flushPromises()

    await wrapper.findAll('button.tab').find((b) => b.text().includes('Volumes'))!.trigger('click')
    await flushPromises()

    expect(urlOf(router)).toBe('/resources/volumes')
    expect(wrapper.get('button.active').text()).toContain('Volumes')
    expect(wrapper.getComponent(SearchInput).props('modelValue')).toBe('')
    expect(wrapper.findAll('thead th.sortable').map((th) => th.attributes('aria-sort')))
      .toEqual(['none', 'none'])
  })
})
