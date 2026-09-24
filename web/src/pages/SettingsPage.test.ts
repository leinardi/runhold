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
import ConfirmDangerDialog from '@/components/ConfirmDangerDialog.vue'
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
  return mountWithQuery(SettingsPage, { stubs: { ConfirmDangerDialog: true, RouterLink: routerLinkStub } })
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
const END_SESSION = 'button[aria-label^="End the terminal session on"]'

describe('SettingsPage — terminal sessions', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    sessionsFixture = []
    sessionMocks.isAdmin = true
    listTerminalSessionsMock.mockImplementation(() => Promise.resolve({
      items: sessionsFixture,
      total: sessionsFixture.length,
    }))

    // jsdom has no matchMedia, and the Appearance section reads the reduced-motion preference on
    // setup, so the page cannot mount without one.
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
    expect(wrapper.findComponent(ConfirmDangerDialog).exists()).toBe(false)

    const rows = wrapper.findAll('.tbl tbody tr')
    const button = rows[1].get(END_SESSION)
    expect(button.text()).toBe('End session')
    expect(button.attributes('aria-label')).toBe('End the terminal session on qbittorrent')
    await button.trigger('click')
    await flushPromises()

    const dialog = wrapper.findComponent(ConfirmDangerDialog)
    expect(dialog.exists()).toBe(true)
    expect(dialog.props('description')).toContain('qbittorrent')
    expect(dialog.props('danger')).toBe(true)

    // Laid out like the agent revoke: wide, the container in bold, and the consequences as steps
    // with what matters most set in bold — not the old coloured list.
    expect(dialog.props('wide')).toBe(true)
    expect(dialog.props('icon')).toBeTruthy()
    expect(dialog.props('confirmIcon')).toBe(dialog.props('icon'))
    const steps = dialog.props('steps') as Array<{ lead?: string; text: string }>
    expect(steps.map((step) => step.lead)).toEqual([
      'The Runhold session ends, and the node agent is asked to detach from it.',
      'Declared configuration is untouched.',
      undefined,
    ])
    expect(steps[2].text).toMatch(/audit log/)

    dialog.vm.$emit('confirm')
    await flushPromises()

    expect(mutationMocks.endTerminalSession).toHaveBeenCalledWith('sess-detached')
    expect(toastMocks.success).toHaveBeenCalled()
    expect(wrapper.findComponent(ConfirmDangerDialog).exists()).toBe(false)
  })

  it('reports a failed end with a toast and leaves the table in place', async () => {
    sessionsFixture = [attachedSession]
    mutationMocks.endTerminalSession.mockRejectedValueOnce(new Error('nope'))

    const wrapper = mountPage()
    await openTerminalSection(wrapper)

    await wrapper.find(END_SESSION).trigger('click')
    wrapper.findComponent(ConfirmDangerDialog).vm.$emit('confirm')
    await flushPromises()

    expect(toastMocks.error).toHaveBeenCalled()
    expect(toastMocks.success).not.toHaveBeenCalled()
    expect(wrapper.findAll('.tbl tbody tr')).toHaveLength(1)
  })

  it('asks a viewer for the admin role instead of calling the admin-only endpoint', async () => {
    sessionMocks.isAdmin = false
    sessionsFixture = [attachedSession]

    const wrapper = mountPage()
    await openTerminalSection(wrapper)

    expect(listTerminalSessionsMock).not.toHaveBeenCalled()
    expect(wrapper.find('.tbl').exists()).toBe(false)
    expect(wrapper.find(END_SESSION).exists()).toBe(false)
    expect(wrapper.text()).toContain('Terminal sessions are admin-only')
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

  it('falls back to Appearance for a missing or unknown section', async () => {
    routerMocks.route.query = { section: 'nope' }

    const wrapper = mountPage()
    await flushPromises()

    expect(activeNavLabel(wrapper)).toBe('Appearance')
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
