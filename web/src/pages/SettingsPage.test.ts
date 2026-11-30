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
import { ref } from 'vue'
import { flushPromises } from '@vue/test-utils'
import SettingsPage from './SettingsPage.vue'
import TerminalEndDialog from '@/components/confirm/TerminalEndDialog.vue'
import { mountWithQuery } from '@/test/mountQuery'
import { routerLinkStub } from '@/test/stubs'
import type { TerminalSession } from '@/api/terminal'

const toastMocks = await vi.hoisted(async () => {
  const { toastSpies } = await import('@/test/mocks')
  return toastSpies()
})
const sessionMocks = vi.hoisted(() => ({ isAdmin: true }))
const mutationMocks = vi.hoisted(() => ({ endTerminalSession: vi.fn(() => Promise.resolve()) }))
const routerMocks = await vi.hoisted(async () => {
  const { reactive } = await import('vue')
  return {
    route: reactive({ query: {} as Record<string, string> }),
    replace: vi.fn(() => Promise.resolve()),
  }
})

// The page imports RouterLink directly, and EmptyState resolves it globally from the router plugin
// this test does not install, so the shared stub serves both through the mock and the mount stubs.
vi.mock('vue-router', async () => {
  const { routerLinkStub } = await import('@/test/stubs')
  return {
    useRoute: () => routerMocks.route,
    useRouter: () => ({ push: vi.fn(), replace: routerMocks.replace }),
    RouterLink: routerLinkStub,
  }
})

vi.mock('@/composables/useToast', () => ({ useToast: () => toastMocks }))

vi.mock('@/composables/useSession', () => ({
  useSession: () => ({ isAdmin: ref(sessionMocks.isAdmin) }),
}))

vi.mock('@/api/mutations', () => ({ endTerminalSession: mutationMocks.endTerminalSession }))

vi.mock('@/api/server', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/server')>()),
  getServerInfo: vi.fn(() => Promise.resolve({ authMode: 'local_admin', registryHosts: [] })),
}))

vi.mock('@/api/agents', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/agents')>()),
  listAgents: vi.fn(() => Promise.resolve([])),
}))

let sessionsFixture: TerminalSession[] = []
const listTerminalSessionsMock = vi.hoisted(() => vi.fn())

vi.mock('@/api/terminal', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/terminal')>()),
  listTerminalSessions: listTerminalSessionsMock,
}))

const attachedSession: TerminalSession = {
  sessionId: 'sess-attached',
  containerId: 'c0ffee1234567890',
  containerName: 'jellyfin',
  nodeId: 'node-castor',
  agentId: 'agent-castor',
  owner: { source: 'local_admin', actor: 'roberto' },
  shell: '/bin/bash',
  state: 'attached',
  startedAt: '2026-07-04T04:00:00Z',
  lastInputAt: '2026-07-04T04:12:00Z',
  attachedAt: '2026-07-04T04:00:01Z',
  attachCount: 1,
}

const detachedSession: TerminalSession = {
  ...attachedSession,
  sessionId: 'sess-detached',
  containerId: 'deadbeef1234567890',
  containerName: 'qbittorrent',
  shell: '/bin/sh',
  state: 'detached',
  detachedAt: '2026-07-04T04:20:00Z',
  attachCount: 3,
}

function mountPage() {
  return mountWithQuery(SettingsPage, { stubs: { AgentRevokeDialog: true, TerminalEndDialog: true, RouterLink: routerLinkStub } })
}

/** Opens the Terminal policy section, which is where the live-session table lives. */
async function openTerminalSection(wrapper: ReturnType<typeof mountPage>) {
  const nav = wrapper.findAll('.settings-nav .set-item')
  const terminal = nav.find((btn) => btn.text() === 'Terminal policy')
  expect(terminal).toBeDefined()

  await terminal!.trigger('click')
  await flushPromises()
}

// The row's End session button, named for its container rather than by an icon alone.
const END_SESSION = 'button[aria-label^="End session on"]'

describe('SettingsPage — terminal sessions', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    sessionsFixture = []
    sessionMocks.isAdmin = true
    listTerminalSessionsMock.mockImplementation(() => Promise.resolve({
      items: sessionsFixture,
      total: sessionsFixture.length,
    }))

    // jsdom has no matchMedia, which the page's components and the reduced-motion store read.
    vi.stubGlobal('matchMedia', () => ({
      matches: false,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    }))

    // TableScrollWrap observes its own width for the pinned-column shadow.
    vi.stubGlobal('ResizeObserver', class {
      observe() {}
      disconnect() {}
    })
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  // QA-137: the page read the system preference afresh on every mount, so returning to Settings
  // cleared a Reduce motion choice made there. The choice is stored and read back.
  it('keeps Reduce motion when Settings is opened again', async () => {
    localStorage.removeItem('runhold.reduceMotion')
    const { useReducedMotion } = await import('@/composables/useReducedMotion')
    useReducedMotion().initReducedMotion()
    const toggle = (w: ReturnType<typeof mountPage>) => w.find('[aria-label="Reduce motion"]')

    const first = mountPage()
    await flushPromises()
    expect(toggle(first).attributes('aria-checked')).toBe('false')
    await toggle(first).trigger('click')
    first.unmount()

    const again = mountPage()
    await flushPromises()
    expect(toggle(again).attributes('aria-checked')).toBe('true')
    expect(document.documentElement.getAttribute('data-reduce-motion')).toBe('true')
    again.unmount()
    localStorage.removeItem('runhold.reduceMotion')
    useReducedMotion().initReducedMotion()
  })

  it('lists every live session with its container, owner, shell and state', async () => {
    sessionsFixture = [attachedSession, detachedSession]

    const wrapper = mountPage()
    await openTerminalSection(wrapper)

    const rows = wrapper.findAll('.tbl tbody tr')
    expect(rows).toHaveLength(2)

    expect(rows[0].text()).toContain('jellyfin')
    expect(rows[0].text()).toContain('roberto')
    expect(rows[0].text()).toContain('/bin/bash')
    expect(rows[0].text()).toContain('attached')
    expect(rows[0].find('a').attributes('href')).toBe('/containers/c0ffee1234567890')

    // Detached reads as neutral: a session nobody is attached to is not a fault.
    expect(rows[1].text()).toContain('detached')
    expect(rows[1].find('.pill').classes()).toContain('neutral')
    expect(rows[0].find('.pill').classes()).toContain('ok')
  })

  it('shows the empty state when no session is running, and says policy is file-defined', async () => {
    const wrapper = mountPage()
    await openTerminalSection(wrapper)

    expect(wrapper.find('.tbl').exists()).toBe(false)
    expect(wrapper.text()).toContain('No terminal sessions are running')
    expect(wrapper.text()).toContain('Session policy')
  })

  it('ends the session the row belongs to once the danger confirm is given', async () => {
    sessionsFixture = [attachedSession, detachedSession]

    const wrapper = mountPage()
    await openTerminalSection(wrapper)

    // No dialog until a row asks for one.
    expect(wrapper.findComponent(TerminalEndDialog).props('open')).toBe(false)

    const rows = wrapper.findAll('.tbl tbody tr')
    const button = rows[1].get(END_SESSION)
    expect(button.text()).toBe('End session')
    expect(button.attributes('aria-label')).toBe('End session on qbittorrent')
    await button.trigger('click')
    await flushPromises()

    // The dialog's own account is SettingsTerminalSection's to test; here, that it names this row.
    const dialog = wrapper.findComponent(TerminalEndDialog)
    expect(dialog.props('open')).toBe(true)
    expect(dialog.props('container')).toBe('qbittorrent')

    dialog.vm.$emit('confirm')
    await flushPromises()

    expect(mutationMocks.endTerminalSession).toHaveBeenCalledWith('sess-detached')
    expect(toastMocks.success).toHaveBeenCalled()
    expect(dialog.props('open')).toBe(false)
    expect(wrapper.findAll('.tbl tbody tr')[1].text()).toContain('Session ended')
  })

  it('reports a failed end with a toast and leaves the table in place', async () => {
    sessionsFixture = [attachedSession]
    mutationMocks.endTerminalSession.mockRejectedValueOnce(new Error('nope'))

    const wrapper = mountPage()
    await openTerminalSection(wrapper)

    await wrapper.find(END_SESSION).trigger('click')
    wrapper.findComponent(TerminalEndDialog).vm.$emit('confirm')
    await flushPromises()

    expect(toastMocks.error).toHaveBeenCalled()
    expect(toastMocks.success).not.toHaveBeenCalled()
    expect(wrapper.findAll('.tbl tbody tr')).toHaveLength(1)
  })

  it('does not claim the list is empty while it is still loading', async () => {
    let resolveList: ((value: { items: TerminalSession[]; total: number }) => void) | undefined
    listTerminalSessionsMock.mockImplementation(() => new Promise((resolve) => {
      resolveList = resolve
    }))

    const wrapper = mountPage()
    await openTerminalSection(wrapper)

    expect(wrapper.text()).not.toContain('No terminal sessions are running')

    resolveList!({ items: [], total: 0 })
    await flushPromises()

    expect(wrapper.text()).toContain('No terminal sessions are running')
  })
})

describe('SettingsPage — section routing', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    sessionMocks.isAdmin = true
    routerMocks.route.query = {}
    vi.stubGlobal('matchMedia', () => ({
      matches: false,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    }))
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    routerMocks.route.query = {}
  })

  function activeNavLabel(wrapper: ReturnType<typeof mountPage>): string {
    return wrapper.get('.settings-nav .set-item.active').text()
  }

  // A nodeless agent problem links to ?section=agents: that section is the only place an agent that
  // never bound to a node, and its last error, can be seen.
  it('selects the Agents section on mount when ?section=agents', async () => {
    routerMocks.route.query = { section: 'agents' }

    const wrapper = mountPage()
    await flushPromises()

    expect(activeNavLabel(wrapper)).toBe('Agents')
    expect(wrapper.text()).toContain('No agents enrolled yet.')
  })

  // The section head says what authentication is; the mode's help says where it is set, rather
  // than repeating the head's sentence word for word (QA-49, activity-settings.md, Authentication).
  it('says where the auth mode is set, without repeating the section head', async () => {
    routerMocks.route.query = { section: 'authentication' }

    const wrapper = mountPage()
    await flushPromises()

    expect(activeNavLabel(wrapper)).toBe('Authentication')
    expect(wrapper.get('.set-row .set-help').text()).toBe("Set in the controller's config file. There is no in-console editor.")
    expect(wrapper.text().match(/How the controller authenticates incoming requests\./g)).toHaveLength(1)
    expect(wrapper.get('.set-row .set-value').text()).toBe('Local admin (bcrypt password file)')
  })

  // A section no Settings page has is corrected in the URL, not just ignored (QA-49): the link the
  // operator copies next must name the section they are looking at.
  it('falls back to Appearance for an unknown section and puts that in the URL', async () => {
    routerMocks.route.query = { section: 'nope' }

    const wrapper = mountPage()
    await flushPromises()

    expect(activeNavLabel(wrapper)).toBe('Appearance')
    expect(routerMocks.replace).toHaveBeenCalledWith({ query: { section: 'appearance' } })
  })

  it('opens Appearance with no section asked, and leaves the URL alone', async () => {
    const wrapper = mountPage()
    await flushPromises()

    expect(activeNavLabel(wrapper)).toBe('Appearance')
    expect(routerMocks.replace).not.toHaveBeenCalled()
  })

  it('writes the chosen section into the query on nav click', async () => {
    const wrapper = mountPage()
    await flushPromises()

    const agents = wrapper.findAll('.settings-nav .set-item').find((btn) => btn.text() === 'Agents')
    await agents!.trigger('click')

    expect(routerMocks.replace).toHaveBeenCalledWith({ query: { section: 'agents' } })
    expect(activeNavLabel(wrapper)).toBe('Agents')
  })
})

// Settings is admin-only (security.md), Appearance aside: it is the reader's own preference.
describe('SettingsPage — viewer', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    sessionMocks.isAdmin = false
    routerMocks.route.query = {}
    vi.stubGlobal('matchMedia', () => ({
      matches: false,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    }))
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    sessionMocks.isAdmin = true
    routerMocks.route.query = {}
  })

  it('shows a viewer the Appearance section and nothing else', async () => {
    const wrapper = mountPage()
    await flushPromises()

    const nav = wrapper.findAll('.settings-nav .set-item').map((btn) => btn.text())
    expect(nav).toEqual(['Appearance'])
  })

  // QA-89: a viewer sees no cluster-wide configuration, so the subtitle does not promise any.
  it('subtitles a viewer\'s page as their appearance preferences', async () => {
    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.text()).toContain('Your appearance preferences')
    expect(wrapper.text()).not.toContain('Cluster-wide configuration')
  })

  it('never asks the admin-only reads behind the other sections', async () => {
    const { getServerInfo } = await import('@/api/server')
    const { listAgents } = await import('@/api/agents')

    mountPage()
    await flushPromises()

    expect(getServerInfo).not.toHaveBeenCalled()
    expect(listAgents).not.toHaveBeenCalled()
    expect(listTerminalSessionsMock).not.toHaveBeenCalled()
  })

  it('opens Appearance when a viewer follows a link to an admin section', async () => {
    routerMocks.route.query = { section: 'agents' }

    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.get('.settings-nav .set-item.active').text()).toBe('Appearance')
    expect(wrapper.text()).not.toContain('No agents enrolled yet.')
    // A real section the role hides is not a broken link: the session may yet say admin.
    expect(routerMocks.replace).not.toHaveBeenCalled()
  })
})
