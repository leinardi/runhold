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
import { mount, flushPromises } from '@vue/test-utils'
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query'
import SettingsPage from './SettingsPage.vue'
import ConfirmDangerDialog from '@/components/ConfirmDangerDialog.vue'
import { makeTestI18n } from '@/test/i18n'
import type { TerminalSession } from '@/api/terminal'

const toastMocks = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn() }))
const sessionMocks = vi.hoisted(() => ({ isAdmin: true }))
const mutationMocks = vi.hoisted(() => ({ endTerminalSession: vi.fn(() => Promise.resolve()) }))

// One stub serves both uses: the page imports RouterLink directly, and EmptyState resolves it
// globally from the router plugin this test does not install. Hoisted because vi.mock's factory
// runs before the module body.
const { routerLinkStub } = vi.hoisted(() => ({
  routerLinkStub: {
    name: 'RouterLink',
    props: ['to'],
    template: '<a :href="to"><slot /></a>',
  },
}))

vi.mock('vue-router', () => ({
  useRouter: () => ({ push: vi.fn() }),
  RouterLink: routerLinkStub,
}))

vi.mock('@/composables/useToast', () => ({ useToast: () => toastMocks }))

vi.mock('@/composables/useSession', () => ({
  useSession: () => ({ isAdmin: ref(sessionMocks.isAdmin) }),
}))

vi.mock('@/api/mutations', () => ({ endTerminalSession: mutationMocks.endTerminalSession }))

vi.mock('@/api/server', () => ({
  serverKeys: { info: () => ['server', 'info'] },
  getServerInfo: vi.fn(() => Promise.resolve({ authMode: 'local_admin', registryHosts: [] })),
}))

vi.mock('@/api/agents', () => ({
  agentKeys: { list: () => ['agents', 'list'] },
  listAgents: vi.fn(() => Promise.resolve([])),
}))

let sessionsFixture: TerminalSession[] = []
const listTerminalSessionsMock = vi.hoisted(() => vi.fn())

vi.mock('@/api/terminal', () => ({
  terminalSessionKeys: {
    all: ['terminal-sessions'],
    list: () => ['terminal-sessions', 'list'],
  },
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
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return mount(SettingsPage, {
    global: {
      stubs: { ConfirmDangerDialog: true, RouterLink: routerLinkStub },
      plugins: [makeTestI18n(), [VueQueryPlugin, { queryClient }]],
    },
  })
}

/** Opens the Terminal policy section, which is where the live-session table lives. */
async function openTerminalSection(wrapper: ReturnType<typeof mountPage>) {
  const nav = wrapper.findAll('.settings-nav .set-item')
  const terminal = nav.find((btn) => btn.text() === 'Terminal policy')
  expect(terminal).toBeDefined()

  await terminal!.trigger('click')
  await flushPromises()
}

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
    await rows[1].find('button.iconact--danger').trigger('click')

    const dialog = wrapper.findComponent(ConfirmDangerDialog)
    expect(dialog.exists()).toBe(true)
    expect(dialog.props('description')).toContain('qbittorrent')
    expect(dialog.props('danger')).toBe(true)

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

    await wrapper.find('button.iconact--danger').trigger('click')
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
    expect(wrapper.find('button.iconact--danger').exists()).toBe(false)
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
