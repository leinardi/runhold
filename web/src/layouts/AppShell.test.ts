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
import { nextTick, reactive, ref } from 'vue'
import { flushPromises } from '@vue/test-utils'
import AppShell from './AppShell.vue'
import {
  __resetRuntimePanel,
  closeRuntimePanel,
  isRuntimePanelOpen,
  openRuntimePanel,
} from '@/composables/useRuntimePanel'
import { mountWithI18n } from '@/test/mount'
import type { Agent } from '@/api/agents'
import { makeAgent } from '@/test/fixtures'
import { stubViewport } from '@/test/viewport'
import { useSidebar } from '@/composables/useSidebar'
import drawerSource from './MobileNavDrawer.vue?raw'
import topbarSource from './Topbar.vue?raw'
import sidebarSource from './Sidebar.vue?raw'

// Mutable refs controlled per test
const mockOfflineAgents = ref<Agent[]>([])
const mockDegradedAgents = ref<Agent[]>([])
const mockIsAdmin = ref(true)

vi.mock('@/composables/useSession', () => ({
  useSession: () => ({ isAdmin: mockIsAdmin, isSessionPending: ref(false) }),
  useSessionRecovery: vi.fn(),
  recoverSession: vi.fn(),
}))

vi.mock('@/composables/useOfflineAgents', () => ({
  useOfflineAgents: () => ({
    offlineAgents: mockOfflineAgents,
    offlineAgentCount: { value: mockOfflineAgents.value.length },
    degradedAgents: mockDegradedAgents,
    degradedAgentCount: { value: mockDegradedAgents.value.length },
  }),
}))
vi.mock('@/composables/useKeyboardNav', () => ({ useKeyboardNav: vi.fn() }))
vi.mock('@/composables/useEventStream', () => ({ useEventStream: vi.fn(), suspendEventStream: vi.fn() }))
const mockIsUnreachable = ref(false)
const mockIsReconnecting = ref(false)
const mockRetryAt = ref<number | null>(null)
const authMocks = vi.hoisted(() => ({ required: { value: false } }))
// The real streamDegraded, for the one describe that asks what a fresh load shows (QA-104).
const streamMocks = vi.hoisted(() => ({ degraded: null as { value: boolean } | null }))
vi.mock('@/composables/useConnectionState', () => ({
  isAuthRequired: authMocks.required,
  useConnectionState: () => ({
    isAuthRequired: authMocks.required,
    authScheme: { value: 'basic' },
    isUnreachable: mockIsUnreachable,
    streamDegraded: streamMocks.degraded ?? ref(false),
    isReconnecting: mockIsReconnecting,
    retryAt: mockRetryAt,
    retryAttempt: ref(2),
  }),
}))
vi.mock('@/composables/useControllerProbe', () => ({ useControllerProbe: () => undefined }))
vi.mock('@/composables/useTimeFormat', () => ({
  formatRelative: (ts: string) => `${ts}-rel`,
}))
const mockRoute = reactive({ path: '/workloads', fullPath: '/workloads' })
vi.mock('vue-router', async () => {
  const { routerLinkStub } = await import('@/test/stubs')
  return {
    RouterLink: routerLinkStub,
    useRoute: () => mockRoute,
  }
})
vi.mock('@lucide/vue', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@lucide/vue')>()
  return {
    ...actual,
    ArrowRight: { template: '<span/>' },
    TriangleAlert: { template: '<span/>' },
  }
})

const stubs = {
  Sidebar: true,
  Topbar: true,
  CommandPalette: true,
  ShortcutOverlay: true,
  ErrorBanner: { template: '<div class="error-banner-stub"><slot /></div>' },
  RetryCountdown: { template: '<span class="retry-stub"/>' },
  RuntimePanelHost: { name: 'RuntimePanelHost', props: ['workspace'], template: '<section class="panel-host-stub" />' },
}

function mountShell() {
  return mountWithI18n(AppShell, { stubs, slots: { default: '<div class="content"/>' } })
}

describe('AppShell / agent banner', () => {
  beforeEach(() => {
    mockOfflineAgents.value = []
    mockDegradedAgents.value = []
    mockIsAdmin.value = true
    mockIsUnreachable.value = false
    mockIsReconnecting.value = false
    mockRetryAt.value = null
  })

  it('renders no banner when all agents healthy', () => {
    const wrapper = mountShell()
    expect(wrapper.find('.agent-banner').exists()).toBe(false)
  })

  it('renders offline-single banner with node name', () => {
    mockOfflineAgents.value = [makeAgent({
      status: 'offline',
      hostname: 'helios',
      displayName: 'helios',
      lastSeenAt: '6m',
    })]
    const wrapper = mountShell()
    const banner = wrapper.find('.agent-banner')
    expect(banner.exists()).toBe(true)
    expect(banner.classes()).toContain('agent-banner--offline')
    expect(banner.text()).toContain('Agent on helios is offline. Some actions are unavailable. Last contact: 6m-rel.')
    expect(banner.find('.agent-banner__faint').attributes('class')).toContain('agent-banner__faint')
  })

  // Shipped in ef69bf41, silently removed in 9b5f0c50 by a test asserting its absence: a degraded
  // agent is connected but cannot reach Docker, and the shell must say so.
  it('renders the degraded banner naming the Docker failure', () => {
    mockDegradedAgents.value = [makeAgent({ status: 'degraded', hostname: 'rhea', displayName: 'rhea', lastSeenAt: '3s' })]
    const wrapper = mountShell()
    const banner = wrapper.find('.agent-banner')
    expect(banner.exists()).toBe(true)
    expect(banner.classes()).toContain('agent-banner--degraded')
    expect(banner.text()).toContain('rhea')
    expect(banner.text()).toContain('cannot reach its local Docker daemon')
    // Still heartbeating, so no "last contact" beside the daemon failure.
    expect(banner.text()).not.toContain('Last contact')
  })

  it('renders the last error for a single degraded agent', () => {
    mockDegradedAgents.value = [makeAgent({
      status: 'degraded',
      hostname: 'rhea',
      displayName: 'rhea',
      lastError: 'docker info: Cannot connect to the Docker daemon',
    })]
    const wrapper = mountShell()
    const lastError = wrapper.find('.agent-banner__last-error')
    expect(lastError.exists()).toBe(true)
    expect(lastError.text()).toContain('docker info: Cannot connect to the Docker daemon')
  })

  it('renders no last-error span when the degraded agent has none', () => {
    mockDegradedAgents.value = [makeAgent({ status: 'degraded', hostname: 'rhea', displayName: 'rhea', lastError: null })]
    const wrapper = mountShell()
    expect(wrapper.find('.agent-banner').exists()).toBe(true)
    expect(wrapper.find('.agent-banner__last-error').exists()).toBe(false)
  })

  it('renders a count for several degraded agents', () => {
    mockDegradedAgents.value = [
      makeAgent({ status: 'degraded', agentId: 'deg-1', hostname: 'rhea', displayName: 'rhea' }),
      makeAgent({ status: 'degraded', agentId: 'deg-2', hostname: 'phoebe', displayName: 'phoebe' }),
    ]
    const wrapper = mountShell()
    const banner = wrapper.find('.agent-banner')
    expect(banner.classes()).toContain('agent-banner--degraded')
    expect(banner.text()).toContain('2 agents cannot reach their local Docker daemon')
  })

  it('links a bound agent to its node', () => {
    mockDegradedAgents.value = [makeAgent({ status: 'degraded', hostname: 'rhea', displayName: 'rhea', nodeId: 'node-7' })]
    const link = mountShell().get('.agent-banner__link')
    expect(link.attributes('href')).toBe('/nodes/node-7')
    expect(link.text()).toContain('View node')
  })

  // The cold start from the bug report: no node row exists, so /nodes/<agentId> would be a dead link.
  it('links a nodeless agent to Settings > Agents', () => {
    mockDegradedAgents.value = [makeAgent({ status: 'degraded', hostname: 'rhea', displayName: 'rhea', nodeId: null })]
    const link = mountShell().get('.agent-banner__link')
    expect(link.attributes('href')).toBe('/settings?section=agents')
    expect(link.text()).toContain('View agent')
  })

  // Settings > Agents is admin-only (security.md), and no page a viewer can open says more about an
  // agent with no node, so the banner states the problem and offers no link.
  it('offers a viewer no link for a nodeless agent', () => {
    mockIsAdmin.value = false
    mockDegradedAgents.value = [makeAgent({ status: 'degraded', hostname: 'rhea', displayName: 'rhea', nodeId: null })]
    const wrapper = mountShell()
    expect(wrapper.find('.agent-banner').exists()).toBe(true)
    expect(wrapper.find('.agent-banner__link').exists()).toBe(false)
  })

  it('still links a viewer to the node of a bound agent', () => {
    mockIsAdmin.value = false
    mockDegradedAgents.value = [makeAgent({ status: 'degraded', hostname: 'rhea', displayName: 'rhea', nodeId: 'node-7' })]
    expect(mountShell().get('.agent-banner__link').attributes('href')).toBe('/nodes/node-7')
  })

  // The precedence assertion: offline wins over degraded, since an offline agent has no transport at
  // all and every fact it reported is frozen.
  it('renders the offline banner when degraded and offline agents coexist', () => {
    mockOfflineAgents.value = [makeAgent({ status: 'offline', agentId: 'off-1', hostname: 'helios', displayName: 'helios' })]
    mockDegradedAgents.value = [makeAgent({ status: 'degraded', agentId: 'deg-1', hostname: 'rhea', displayName: 'rhea' })]
    const wrapper = mountShell()
    const banner = wrapper.find('.agent-banner')
    expect(banner.classes()).toContain('agent-banner--offline')
    expect(banner.text()).toContain('helios')
    expect(banner.text()).not.toContain('rhea')
  })

  // While the controller is unreachable the agent report is frozen, and the connection-lost banner
  // is the one that explains why actions are unavailable (console kit: agentOffline && !connLost).
  it('hides the agent banner while the controller is unreachable', () => {
    mockOfflineAgents.value = [makeAgent({ status: 'offline', hostname: 'helios', displayName: 'helios' })]
    mockIsUnreachable.value = true
    expect(mountShell().find('.agent-banner').exists()).toBe(false)
  })
})

describe('AppShell / connection banner', () => {
  beforeEach(() => {
    mockOfflineAgents.value = []
    mockDegradedAgents.value = []
    mockIsUnreachable.value = false
    mockIsReconnecting.value = false
    mockRetryAt.value = null
  })

  // One connection-lost banner, not two: a second strip above the top bar used to repeat it.
  it('renders exactly one banner while the controller is unreachable', () => {
    mockIsUnreachable.value = true
    expect(mountShell().findAll('.error-banner-stub')).toHaveLength(1)
  })

  it('states the reconnect countdown inside that banner while backing off', () => {
    mockIsUnreachable.value = true
    mockIsReconnecting.value = true
    mockRetryAt.value = Date.now() + 4_000
    expect(mountShell().find('.error-banner-stub .retry-stub').exists()).toBe(true)
  })

  it('renders no connection banner while connected', () => {
    expect(mountShell().find('.error-banner-stub').exists()).toBe(false)
  })
})

// The runtime panel docks at the bottom of the workspace, below the page and inside the content
// column; while it is open the shell stops growing past the viewport so the page scrolls above it.
describe('AppShell / runtime panel', () => {
  beforeEach(() => {
    mockOfflineAgents.value = []
    mockDegradedAgents.value = []
    mockIsUnreachable.value = false
    mockRoute.path = '/workloads'
    __resetRuntimePanel()
  })

  afterEach(() => {
    const root = document.documentElement
    root.scrollTop = 0
    Reflect.deleteProperty(root, 'scrollHeight')
    Reflect.deleteProperty(root, 'clientHeight')
  })

  // jsdom has no layout: every box is 0 px tall until a test says otherwise.
  function size(el: Element, scrollHeight: number, clientHeight: number) {
    Object.defineProperty(el, 'scrollHeight', { value: scrollHeight, configurable: true })
    Object.defineProperty(el, 'clientHeight', { value: clientHeight, configurable: true })
  }

  function openPanel() {
    openRuntimePanel({ kind: 'runtime', targetType: 'container', targetId: 'ctr-1', title: 'api', tab: 'logs' })
  }

  it('mounts the panel host after the page, measured against the workspace', async () => {
    const wrapper = mountShell()
    // The workspace element reaches the host once the shell has rendered and its ref is set.
    await nextTick()
    const workspace = wrapper.get('.shell__workspace')
    const children = [...wrapper.get('.shell__body').element.children].map((el) => el.className)

    expect(children).toEqual(['shell__page', 'shell__workspace', 'panel-host-stub'])
    expect(wrapper.getComponent({ name: 'RuntimePanelHost' }).props('workspace')).toBe(workspace.element)
  })

  it('pins the shell to the viewport only while the panel is open', async () => {
    const wrapper = mountShell()
    expect(wrapper.get('.shell__body').classes()).not.toContain('shell__body--ws')

    openPanel()
    await nextTick()
    expect(wrapper.get('.shell__body').classes()).toContain('shell__body--ws')

    closeRuntimePanel()
    await nextTick()
    expect(wrapper.get('.shell__body').classes()).not.toContain('shell__body--ws')
  })

  // A detail band covers the top bar only while both stick inside the one scroller.
  it('scrolls the top bar and the page in one box', () => {
    const page = mountShell().get('.shell__page')

    expect(page.element.firstElementChild?.tagName.toLowerCase()).toBe('topbar-stub')
    expect(page.find('main.shell__content').exists()).toBe(true)
  })

  it('keeps the page where it was scrolled when the panel opens and closes', async () => {
    const wrapper = mountShell()
    const page = wrapper.get('.shell__page').element
    const root = document.documentElement
    size(root, 2000, 600)
    size(page, 2000, 300)

    root.scrollTop = 400
    openPanel()
    await nextTick()
    expect(page.scrollTop).toBe(400)

    page.scrollTop = 700
    closeRuntimePanel()
    await nextTick()
    expect(root.scrollTop).toBe(700)
  })

  // A 600 px window, and 300 px of it left for the page's box beside the panel.
  it.each([
    ['scrolled to its end', 1400, 2000, 2000],
    ['a fraction of a pixel short of its end', 1399.5, 2000, 2000],
    ['short of its end', 1300, 2000, 1300],
    ['at the top of a page that fits whole', 0, 600, 0],
  ])('opens on a page %s', async (_where, from, height, to) => {
    const wrapper = mountShell()
    const page = wrapper.get('.shell__page').element
    const root = document.documentElement
    size(root, height, 600)
    size(page, height, 300)

    root.scrollTop = from
    openPanel()
    await nextTick()
    // The browser clamps the box's full height to its last scroll position; jsdom stores it.
    expect(page.scrollTop).toBe(to)
  })

  describe('focus given back on close', () => {
    // Opens the panel from a control of the page and closes it, with the control drawn at top.
    async function closeWithOpenerAt(top: number, inMain = true) {
      const wrapper = mountShell()
      document.body.appendChild(wrapper.element)
      const opener = document.createElement('button')
      opener.getBoundingClientRect = () => new DOMRect(0, top, 80, 32)
      const reveal = vi.fn()
      opener.scrollIntoView = reveal
      const main = wrapper.get('main').element as HTMLElement
      main.scrollIntoView = reveal
      main.getBoundingClientRect = () => new DOMRect(0, -1200, 800, 3000)
      if (inMain) main.appendChild(opener)
      const topbar = document.createElement('header')
      topbar.className = 'topbar'
      topbar.getBoundingClientRect = () => new DOMRect(0, 0, 800, 54)
      document.body.appendChild(topbar)

      openRuntimePanel({ kind: 'runtime', targetType: 'container', targetId: 'ctr-1', title: 'api', tab: 'inspect' }, opener)
      await nextTick()
      closeRuntimePanel()
      await nextTick()

      expect(document.activeElement).toBe(inMain ? opener : main)
      topbar.remove()
      wrapper.element.remove()
      return reveal
    }

    it.each([['above the page', -1200], ['under the top bar', 20], ['below the page', 5000]])(
      'reveals the opener %s', async (_where, top) => {
        expect(await closeWithOpenerAt(top)).toHaveBeenCalledExactlyOnceWith({ block: 'center' })
      },
    )

    it('leaves the page alone when the opener is in view', async () => {
      expect(await closeWithOpenerAt(300)).not.toHaveBeenCalled()
    })

    it('leaves the page alone when the opener has gone', async () => {
      expect(await closeWithOpenerAt(-1200, false)).not.toHaveBeenCalled()
    })
  })

  it('closes the panel when the route changes', async () => {
    mountShell()
    openPanel()

    mockRoute.path = '/containers'
    await nextTick()

    expect(isRuntimePanelOpen.value).toBe(false)
  })

  it('gives focus to the page when the control that opened the panel is gone', async () => {
    const wrapper = mountShell()
    document.body.appendChild(wrapper.element)

    const opener = document.createElement('button')
    document.body.appendChild(opener)
    openRuntimePanel({ kind: 'runtime', targetType: 'container', targetId: 'ctr-1', title: 'api', tab: 'logs' }, opener)
    opener.remove()

    closeRuntimePanel()

    expect(document.activeElement).toBe(wrapper.get('main.shell__content').element)
    wrapper.element.remove()
  })
})

// QA-102: every page starts with a skip link (accessibility.md) that lands on the content.
describe('AppShell / skip link', () => {
  it('is the first focusable element and moves focus to main', async () => {
    const wrapper = mountWithI18n(AppShell, { stubs, slots: { default: '<div class="content"/>' }, attach: true })
    const link = wrapper.get('a.skip-link')

    expect(wrapper.element.querySelector('a, button, [tabindex]:not([tabindex="-1"])')).toBe(link.element)
    expect(link.text()).toBe('Skip to content')
    expect(link.attributes('href')).toBe('#main-content')

    await link.trigger('click')

    expect(document.activeElement).toBe(wrapper.get('main#main-content').element)
    wrapper.unmount()
  })
})

// QA-76: on a phone the navigation is a modal sheet. Closed, it is not rendered, so Tab never walks
// its links off-screen; open, Esc closes it and hands focus back; a navigation closes it.
describe('AppShell / mobile navigation', () => {
  const { mobileOpen } = useSidebar()

  beforeEach(() => {
    stubViewport(true)
    mobileOpen.value = false
    mockRoute.fullPath = '/workloads'
    authMocks.required.value = false
    mockIsUnreachable.value = false
  })

  afterEach(() => {
    mobileOpen.value = false
    vi.unstubAllGlobals()
  })

  // A sidebar with one link, so focus has a nav item to land on and a link can be picked.
  const SidebarStub = { name: 'Sidebar', template: '<nav><a class="sidebar__link" href="/workloads">Workloads</a></nav>' }

  function mountPhone() {
    return mountWithI18n(AppShell, {
      stubs: { ...stubs, Sidebar: SidebarStub },
      slots: { default: '<div class="content"/>' },
      attach: true,
    })
  }

  it('renders no navigation while the sheet is closed', () => {
    const wrapper = mountPhone()

    expect(wrapper.findComponent(SidebarStub).exists()).toBe(false)
    expect(document.querySelector('#mobile-nav')).toBeNull()
  })

  it('opens as a labelled sheet with a Close button, and Esc closes it and returns focus', async () => {
    const opener = document.createElement('button')
    document.body.appendChild(opener)
    opener.focus()
    mountPhone()

    mobileOpen.value = true
    await flushPromises()
    const sheet = document.querySelector<HTMLElement>('#mobile-nav')!
    expect(sheet.getAttribute('role')).toBe('dialog')
    expect(sheet.querySelector('.mobile-nav__close')!.getAttribute('aria-label')).toBe('Close navigation')
    expect(document.activeElement).toBe(sheet.querySelector('a.sidebar__link'))

    sheet.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    await flushPromises()

    expect(mobileOpen.value).toBe(false)
    expect(document.querySelector('#mobile-nav')).toBeNull()
    expect(document.activeElement).toBe(opener)
    opener.remove()
  })

  it('closes from its Close button', async () => {
    mountPhone()
    mobileOpen.value = true
    await flushPromises()

    document.querySelector<HTMLButtonElement>('.mobile-nav__close')!.click()
    await flushPromises()

    expect(mobileOpen.value).toBe(false)
  })

  it('closes when a link to the page already open is picked', async () => {
    mountPhone()
    mobileOpen.value = true
    await flushPromises()

    document.querySelector<HTMLAnchorElement>('#mobile-nav a.sidebar__link')!.click()
    await flushPromises()

    expect(mockRoute.fullPath).toBe('/workloads')
    expect(mobileOpen.value).toBe(false)
  })

  it('closes when the route changes', async () => {
    mountPhone()
    mobileOpen.value = true
    await flushPromises()

    mockRoute.fullPath = '/containers'
    await flushPromises()

    expect(mobileOpen.value).toBe(false)
  })
})

// jsdom has no layout. A position: fixed sidebar would leave the sheet zero wide and its Close button
// off-screen, so on a phone the sidebar flows inside the sheet. The scrim covers the sticky detail band
// and the fixed action bar, and starts below the top bar, which stays visible.
describe('MobileNavDrawer / layout', () => {
  it('lets the sidebar give the sheet its width, below the Close button', () => {
    const phone = sidebarSource.slice(sidebarSource.indexOf('@media (max-width: 768px)'))
    expect(phone).not.toMatch(/position: fixed|translateX/)
  })

  it('dims every page layer but leaves the top bar uncovered', () => {
    const scrim = /\.mobile-nav__scrim \{([^}]*)\}/.exec(drawerSource)![1]
    expect(scrim).toContain('inset: var(--topbar-h) 0 0;')
    expect(scrim).toContain('z-index: var(--z-overlay);')
    expect(topbarSource).toMatch(/\.topbar \{[^}]*height: var\(--topbar-h\);/)
  })
})

// QA-104: before the stream's first connect nothing has been lost, so a fresh load shows no "live
// updates paused" banner. It appears if 3 s pass with no connect.
describe('AppShell / first load', () => {
  afterEach(async () => {
    const actual = await vi.importActual<typeof import('@/composables/useConnectionState')>('@/composables/useConnectionState')
    actual.__resetStreamGrace()
    streamMocks.degraded = null
    vi.useRealTimers()
  })

  it('shows no stream banner on first render, and shows it once the grace runs out', async () => {
    vi.useFakeTimers()
    const actual = await vi.importActual<typeof import('@/composables/useConnectionState')>('@/composables/useConnectionState')
    actual.streamConnected.value = false
    actual.__resetStreamGrace()
    actual.beginStreamGrace()
    streamMocks.degraded = actual.streamDegraded
    authMocks.required.value = false
    mockIsUnreachable.value = false

    const wrapper = mountShell()
    await nextTick()
    expect(wrapper.find('.error-banner-stub').exists()).toBe(false)

    vi.advanceTimersByTime(3_000)
    await nextTick()
    expect(wrapper.find('.error-banner-stub').exists()).toBe(true)
  })
})
