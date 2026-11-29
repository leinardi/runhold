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

import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { ref } from 'vue'
import { describe, expect, it, vi, beforeEach } from 'vitest'
import { flushPromises, RouterLinkStub } from '@vue/test-utils'
import Topbar from './Topbar.vue'
import { MOBILE_NAV_ID, useSidebar } from '@/composables/useSidebar'
import { mountWithI18n } from '@/test/mount'
import { __resetRuntimePanel, openRuntimePanel } from '@/composables/useRuntimePanel'

const invalidateQueries = vi.fn().mockResolvedValue(undefined)
const isUnreachable = ref(false)
const connectionState = ref<'connected' | 'degraded' | 'unauthenticated' | 'unreachable'>('connected')

vi.mock('vue-router', () => ({
  useRoute: () => ({ path: '/workloads', name: 'workloads', params: {} }),
}))

// The active reads a refresh finds afterwards; none by default, so a refresh finds nothing failed.
let activeQueries: { state: { status: string; errorUpdatedAt: number; error: unknown } }[] = []
const queryCache = { getAll: () => [], findAll: () => activeQueries, subscribe: () => () => {} }
vi.mock('@tanstack/vue-query', () => ({
  useQueryClient: () => ({ invalidateQueries, getQueryCache: () => queryCache }),
}))

const refreshControllerStatus = vi.hoisted(() => vi.fn())
vi.mock('@/composables/useControllerProbe', () => ({ controllerStatus: ref(null), refreshControllerStatus }))

vi.mock('@/composables/useConnectionState', () => ({
  isAuthRequired: { value: false },
  useConnectionState: () => ({
    isUnreachable,
    connectionState,
    streamConnected: ref(true),
    isReconnecting: ref(false),
    lastHeartbeatAt: ref(null),
    retryAt: ref(null),
    retryAttempt: ref(0),
  }),
}))

vi.mock('@/composables/useCommandPalette', () => ({
  useCommandPalette: () => ({ open: vi.fn() }),
}))

vi.mock('@/composables/useTheme', () => ({
  useTheme: () => ({ theme: ref('system'), setTheme: vi.fn() }),
}))

const toast = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn() }))
vi.mock('@/composables/useToast', () => ({ useToast: () => toast }))


const session = vi.hoisted(() => ({
  user: null as null | { subject: string; displayName: string; role: 'admin' | 'viewer'; source: string },
}))

vi.mock('@/composables/useSession', async () => {
  const { computed, ref } = await import('vue')
  const user = ref(session.user)
  return {
    useSession: () => {
      user.value = session.user
      return {
        user,
        isAdmin: computed(() => user.value?.role === 'admin'),
        userInitials: () => user.value?.displayName.slice(0, 2) ?? '—',
      }
    },
  }
})

vi.mock('@/lib/shortcuts', () => ({
  commandPaletteShortcutLabel: () => '⌘K',
}))

vi.mock('@vueuse/core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@vueuse/core')>()),
  useIntervalFn: () => ({ pause: vi.fn(), resume: vi.fn() }),
  useEventListener: vi.fn(),
}))

const stubs = {
  RouterLink: RouterLinkStub,
  ChevronDown: true,
  Menu: true,
  Monitor: true,
  Moon: true,
  RefreshCw: true,
  Search: true,
  Sun: true,
}

describe('Topbar refresh button', () => {
  beforeEach(() => {
    invalidateQueries.mockClear()
    toast.success.mockClear()
    toast.error.mockClear()
    activeQueries = []
    isUnreachable.value = false
    connectionState.value = 'connected'
  })

  // QA-166: invalidateQueries resolves even when every refetch failed, which once toasted "In sync
  // with the controller" on a console that had loaded nothing.
  it('says the refresh failed, not that it is in sync, when the reads failed', async () => {
    activeQueries = [{ state: { status: 'error', errorUpdatedAt: Number.MAX_SAFE_INTEGER, error: new Error('Sign-in required') } }]
    const wrapper = mountWithI18n(Topbar, { stubs })

    await wrapper.get('button[aria-label*="Refresh backend data"]').trigger('click')
    await flushPromises()

    expect(toast.success).not.toHaveBeenCalled()
    expect(toast.error).toHaveBeenCalledWith('Refresh failed', { description: '1 of 1 reads failed: Sign-in required' })
    expect(wrapper.get('button[aria-label*="Refresh backend data"]').attributes('aria-label')).toContain('nothing loaded yet')
  })

  // The configs and secrets resync is by design (QA round 2): the tooltip says what Refresh reads,
  // and when objects made outside Runhold arrive.
  it('says it re-reads the controller, and when outside configs and secrets appear', () => {
    const wrapper = mountWithI18n(Topbar, { stubs })

    const title = wrapper.get('button[aria-label*="Refresh backend data"]').attributes('title')
    expect(title).toContain('Re-read the controller')
    expect(title).toContain('Configs and secrets made outside Runhold appear within about 5 minutes')
  })

  it('invalidates all queries on refresh', async () => {
    const wrapper = mountWithI18n(Topbar, { stubs })

    const refreshBtn = wrapper.find('button[aria-label*="Refresh backend data"]')
    await refreshBtn.trigger('click')
    await flushPromises()

    expect(invalidateQueries).toHaveBeenCalledOnce()
    expect(invalidateQueries).toHaveBeenCalledWith()
  })

  // A manual refresh that left the diagnostics popover on its old probe would say "Updated just now"
  // above agent counts from a minute ago.
  it('re-probes the controller status on refresh', async () => {
    refreshControllerStatus.mockClear()
    const wrapper = mountWithI18n(Topbar, { stubs })

    await wrapper.find('button[aria-label*="Refresh backend data"]').trigger('click')
    await flushPromises()

    expect(refreshControllerStatus).toHaveBeenCalledOnce()
  })

  it('does not call invalidateQueries when disconnected', async () => {
    isUnreachable.value = true
    connectionState.value = 'unreachable'
    const wrapper = mountWithI18n(Topbar, { stubs })

    const refreshBtn = wrapper.find('button[aria-label*="Refresh backend data"]')
    await refreshBtn.trigger('click')
    await flushPromises()

    expect(invalidateQueries).not.toHaveBeenCalled()
  })

  // Logs, terminal and inspect own their own streaming refresh (panels-and-overlays.md), so the
  // page-wide one steps aside while the panel is open.
  it('is hidden while the runtime panel is open', async () => {
    const wrapper = mountWithI18n(Topbar, { stubs })
    const refresh = () => wrapper.find('button[aria-label*="Refresh backend data"]')
    expect(refresh().exists()).toBe(true)

    openRuntimePanel({ kind: 'runtime', targetType: 'container', targetId: 'ctr-1', title: 'web', tab: 'logs' })
    await flushPromises()
    expect(refresh().exists()).toBe(false)

    __resetRuntimePanel()
    await flushPromises()
    expect(refresh().exists()).toBe(true)
  })
})

describe('Topbar controller health', () => {
  beforeEach(() => {
    isUnreachable.value = false
    connectionState.value = 'connected'
  })

  it('pulses the health dot while connected', () => {
    const wrapper = mountWithI18n(Topbar, { stubs })

    expect(wrapper.find('.topbar__health-dot').classes()).toContain('pulse')
  })

  it('keeps the health dot static while disconnected', () => {
    isUnreachable.value = true
    connectionState.value = 'unreachable'
    const wrapper = mountWithI18n(Topbar, { stubs })

    expect(wrapper.find('.topbar__health-dot').classes()).not.toContain('pulse')
  })
})

// Each state has its own appearance. A degraded controller is answering, so painting it in danger
// tokens beside a working console would send an operator looking for an outage that is not there.
describe('Topbar health indicator states', () => {
  beforeEach(() => {
    isUnreachable.value = false
    connectionState.value = 'connected'
  })

  it.each([
    ['connected', 'Connected', false, false],
    ['degraded', 'Degraded', false, true],
    // A sign-in the console needs is not an outage: warn tokens, and it says what is needed.
    ['unauthenticated', 'Sign-in required', false, true],
    ['unreachable', 'Controller unreachable', true, false],
  ] as const)('renders %s', (state, label, bad, degraded) => {
    connectionState.value = state
    isUnreachable.value = state === 'unreachable'

    const wrapper = mountWithI18n(Topbar, { stubs })
    const health = wrapper.find('.topbar__health')

    expect(health.text()).toContain(label)
    expect(health.classes().includes('topbar__health--bad')).toBe(bad)
    expect(health.classes().includes('topbar__health--degraded')).toBe(degraded)
  })

  // The dot pulses only when everything is fine: a degraded console is not "live", and a pulsing
  // dot is the one thing on the bar that says it is.
  it('does not pulse while degraded', () => {
    connectionState.value = 'degraded'

    const wrapper = mountWithI18n(Topbar, { stubs })

    expect(wrapper.find('.topbar__health-dot').classes()).not.toContain('pulse')
  })

  // The indicator is now a control, and it says so: a dialog opens from it, and a keyboard user
  // needs to know that before pressing it.
  it('announces itself as a dialog trigger', () => {
    const wrapper = mountWithI18n(Topbar, { stubs })
    const health = wrapper.get('button.topbar__health')

    expect(health.attributes('aria-haspopup')).toBe('dialog')
    expect(health.attributes('aria-expanded')).toBe('false')
    expect(health.attributes('aria-label')).toContain('Controller status')
  })

  // The chevron is the visual half of "this opens something"; the title says what.
  it('shows a decorative chevron and a diagnostics tooltip', () => {
    const health = mountWithI18n(Topbar, { stubs }).get('button.topbar__health')

    expect(health.get('.topbar__health-chevron').attributes('aria-hidden')).toBe('true')
    expect(health.attributes('title')).toContain('diagnostics')
  })

  it('reports itself expanded once the popover opens', async () => {
    const wrapper = mountWithI18n(Topbar, { stubs })

    await wrapper.get('button.topbar__health').trigger('click')
    await flushPromises()

    expect(wrapper.get('button.topbar__health').attributes('aria-expanded')).toBe('true')
  })

  it('re-probes the controller status when the popover opens', async () => {
    refreshControllerStatus.mockClear()
    const wrapper = mountWithI18n(Topbar, { stubs })

    await wrapper.get('button.topbar__health').trigger('click')
    await flushPromises()

    expect(refreshControllerStatus).toHaveBeenCalledOnce()
  })

  // The refresh tooltip and the popover's Cached data line are the same answer, so they come from
  // the same computation rather than two that drift apart.
  it('hands the popover the freshness the refresh tooltip shows', async () => {
    const wrapper = mountWithI18n(Topbar, { stubs })
    await wrapper.get('button[aria-label*="Refresh backend data"]').trigger('click')
    await flushPromises()

    await wrapper.get('button.topbar__health').trigger('click')
    await flushPromises()

    const popover = wrapper.findComponent({ name: 'ControllerStatusPopover' })
    const tooltip = wrapper.find('button[aria-label*="Refresh backend data"]').attributes('title')

    expect(popover.exists()).toBe(true)
    expect(tooltip).toContain(popover.props('freshness') as string)
  })
})

// The name reads as a sentence; the tooltip keeps its short form.
describe('Topbar theme toggle', () => {
  it('names the current theme and what a click does', () => {
    const wrapper = mountWithI18n(Topbar, { stubs })
    const toggle = wrapper.find('.topbar__theme-toggle')

    expect(toggle.attributes('aria-label')).toBe('Theme: System. Click to switch theme.')
    expect(toggle.attributes('title')).toBe('Theme: System · click to switch')
  })
})

// The chip opens what the session knows about the operator, and where an admin changes how the
// controller authenticates. There is no sign-out to offer: the session is the auth mode's.
describe('Topbar account chip', () => {
  function popoverText(): string {
    return document.body.querySelector('[role="dialog"][aria-label="Account details"]')?.textContent ?? ''
  }

  async function openAccount(user: NonNullable<typeof session.user>) {
    session.user = user
    const wrapper = mountWithI18n(Topbar, { stubs, attach: true })
    await wrapper.get('button.topbar__user-chip').trigger('click')
    await flushPromises()
    return wrapper
  }

  it('names the operator in one translated label, for both its name and its tooltip', () => {
    session.user = { subject: 'roberto', displayName: 'roberto', role: 'admin', source: 'reverse_proxy' }
    const chip = mountWithI18n(Topbar, { stubs }).get('button.topbar__user-chip')

    expect(chip.attributes('aria-label')).toBe('Account: roberto, admin. Open account details.')
    expect(chip.attributes('title')).toBe(chip.attributes('aria-label'))
    expect(chip.attributes('aria-haspopup')).toBe('dialog')
  })

  it('shows the name, the role and the authentication mode, with a settings link for an admin', async () => {
    const wrapper = await openAccount({ subject: 'roberto', displayName: 'roberto', role: 'admin', source: 'reverse_proxy' })

    expect(wrapper.get('button.topbar__user-chip').attributes('aria-expanded')).toBe('true')
    const text = popoverText()
    expect(text).toContain('roberto')
    expect(text).toContain('admin')
    expect(text).toContain('Reverse proxy')
    const link = wrapper.findComponent(RouterLinkStub)
    expect(link.props('to')).toBe('/settings?section=authentication')
    expect(link.text()).toBe('Authentication settings')
    expect(text).not.toMatch(/sign out|log out|logout/i)
  })

  it('offers a viewer no settings link, and reads an unknown mode as sent', async () => {
    const wrapper = await openAccount({ subject: 'ops', displayName: 'ops', role: 'viewer', source: 'oidc' })

    expect(popoverText()).toContain('oidc')
    expect(wrapper.findComponent(RouterLinkStub).exists()).toBe(false)
  })
})

// QA-103: at 768 px and below every top-bar control is a 44px touch target (viewports.md). jsdom
// applies no stylesheet, so the rule is what is pinned here; measured in Chromium at 390 px.
describe('Topbar touch targets on a phone', () => {
  const source = readFileSync(resolve(process.cwd(), 'src/layouts/Topbar.vue'), 'utf8')
  const phone = source.slice(source.indexOf('@media (max-width: 768px)'))

  it('makes the hamburger, refresh, theme and health controls 44px', () => {
    expect(phone).toMatch(/\.topbar__health,\s*\.topbar__hamburger,\s*\.topbar__icon-btn \{\s*min-width: 44px;\s*min-height: 44px;/)
  })
})

// QA-76: the hamburger says whether the navigation sheet is open, which sheet it controls, and what
// a press will do.
describe('Topbar hamburger', () => {
  it('reports the navigation sheet closed, then open, and names the action a press takes', async () => {
    const { mobileOpen } = useSidebar()
    mobileOpen.value = false
    const wrapper = mountWithI18n(Topbar, { stubs })
    const hamburger = wrapper.get('.topbar__hamburger')

    expect(hamburger.attributes('aria-expanded')).toBe('false')
    expect(hamburger.attributes('aria-controls')).toBe(MOBILE_NAV_ID)
    expect(hamburger.attributes('aria-label')).toBe('Open navigation')

    await hamburger.trigger('click')

    expect(mobileOpen.value).toBe(true)
    expect(hamburger.attributes('aria-expanded')).toBe('true')
    expect(hamburger.attributes('aria-label')).toBe('Close navigation')
    mobileOpen.value = false
  })
})
