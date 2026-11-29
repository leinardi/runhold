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

// The shell end to end across a lost sign-in: real connection state, session, client, probe, event
// stream, runtime panel and terminal, with only the network, the sockets and xterm replaced. The
// other AppShell tests stub those layers; these prove they tear down and come back together.

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, reactive } from 'vue'
import { flushPromises } from '@vue/test-utils'
import AppShell from './AppShell.vue'
import { apiFetch } from '@/api/client'
import { mountWithQuery } from '@/test/mountQuery'
import {
  clearAuthRequired,
  isAuthRequired,
  isReconnecting,
  recordRestSuccess,
  streamConnected,
} from '@/composables/useConnectionState'
import { refreshControllerStatus } from '@/composables/useControllerProbe'
import { useCommandPalette } from '@/composables/useCommandPalette'
import { __resetRuntimePanel, isRuntimePanelOpen, openRuntimePanel } from '@/composables/useRuntimePanel'
import { useSession } from '@/composables/useSession'
import type { RuntimeTab } from '@/lib/runtimePanelTarget'

const mockRoute = reactive({ path: '/workloads', name: 'workloads', params: {}, query: {} })
vi.mock('vue-router', async () => {
  const { routerLinkStub } = await import('@/test/stubs')
  return {
    RouterLink: routerLinkStub,
    useRoute: () => mockRoute,
    useRouter: () => ({ push: vi.fn(), replace: vi.fn() }),
  }
})
vi.mock('@/composables/useKeyboardNav', () => ({ useKeyboardNav: vi.fn() }))
vi.mock('@/composables/useAgentBanner', async () => {
  const { ref } = await import('vue')
  return { useAgentBanner: () => ref(null) }
})

const logMocks = vi.hoisted(() => ({
  startContainerLogs: vi.fn(),
  renewLogStream: vi.fn(),
  stopLogStream: vi.fn(),
  unsubscribe: vi.fn(),
}))
vi.mock('@/api/logs', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/logs')>()),
  startContainerLogs: logMocks.startContainerLogs,
  renewLogStream: logMocks.renewLogStream,
  stopLogStream: logMocks.stopLogStream,
}))
vi.mock('@/api/logEvents', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/logEvents')>()),
  subscribeLogStream: vi.fn(() => logMocks.unsubscribe),
}))
vi.mock('@/api/containers', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/containers')>()),
  listAllContainers: vi.fn().mockResolvedValue({ items: [], total: 0 }),
}))
vi.mock('@/api/tasks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/tasks')>()),
  listTasks: vi.fn().mockResolvedValue({ items: [], total: 0 }),
}))

const terminalMocks = vi.hoisted(() => ({
  useTerminalStream: vi.fn(),
  close: vi.fn(),
  dispose: vi.fn(),
}))
vi.mock('@/composables/useTerminalStream', () => ({ useTerminalStream: terminalMocks.useTerminalStream }))
vi.mock('@xterm/xterm', () => ({
  Terminal: vi.fn().mockImplementation(function TerminalMock() {
    return {
      cols: 80,
      rows: 24,
      open: vi.fn(),
      write: vi.fn(),
      dispose: terminalMocks.dispose,
      loadAddon: vi.fn(),
      onData: vi.fn(),
      reset: vi.fn(),
      focus: vi.fn(),
    }
  }),
}))
vi.mock('@xterm/addon-fit', () => ({
  FitAddon: vi.fn().mockImplementation(function FitAddonMock() {
    return { fit: vi.fn() }
  }),
}))
vi.mock('@xterm/xterm/css/xterm.css', () => ({}))

const VIEWER = { subject: 'ada', displayName: 'Ada Viewer', role: 'viewer', source: 'reverse_proxy' }
const ADMIN = { subject: 'ada', displayName: 'Ada Admin', role: 'admin', source: 'reverse_proxy' }
const HEALTHY = {
  version: 'devel',
  startedAt: '2026-10-17T10:00:00Z',
  uptimeSeconds: 60,
  db: { ok: true },
  agents: { total: 1, online: 1, degraded: 0, offline: 0, revoked: 0 },
  lastScan: null,
  auditSinks: [],
  stream: { heartbeatIntervalSeconds: 15 },
}

interface Answer {
  status: number
  body?: unknown
  challenge?: string
}

const OK: Answer = { status: 200, body: {} }
const UNAUTHORIZED: Answer = {
  status: 401,
  body: { code: 'unauthorized', message: 'sign in' },
  challenge: 'Basic realm="runhold"',
}

// What the controller answers, per path, changed by a test as the sign-in comes and goes.
const server: { me: Answer; status: Answer; other: Answer } = { me: OK, status: OK, other: OK }
let tickets = 0

function respond(answer: Answer) {
  return {
    ok: answer.status >= 200 && answer.status < 300,
    status: answer.status,
    statusText: String(answer.status),
    headers: new Headers(answer.challenge ? { 'WWW-Authenticate': answer.challenge } : {}),
    json: () => (answer.body === undefined ? Promise.reject(new SyntaxError('no body')) : Promise.resolve(answer.body)),
  }
}

function serve(url: string) {
  if (url === '/api/me') return respond(server.me)
  if (url === '/api/controller/status') return respond(server.status)
  if (url === '/api/stream/tickets') {
    if (server.other.status !== 200) return respond(server.other)
    tickets++
    return respond({ status: 200, body: { ticket: 'tk-' + String(tickets), route: 'events', expiresAt: '' } })
  }
  return respond(server.other)
}

interface MockSocket {
  close: ReturnType<typeof vi.fn>
  onopen: (() => void) | null
}

const sockets: MockSocket[] = []

class MockWebSocket {
  static CONNECTING = 0
  static OPEN = 1
  static CLOSING = 2
  static CLOSED = 3
  readyState = MockWebSocket.OPEN
  onopen: (() => void) | null = null
  onclose: (() => void) | null = null
  onerror: (() => void) | null = null
  onmessage: (() => void) | null = null
  close = vi.fn(() => {
    this.readyState = MockWebSocket.CLOSED
    this.onclose?.()
  })
  constructor(public url: string) {
    sockets.push(this)
  }
}

class MockResizeObserver {
  observe = vi.fn()
  disconnect = vi.fn()
}

// A page whose one action is admin-only, standing in for every page that gates on the role.
const AdminPage = defineComponent({
  setup() {
    return { isAdmin: useSession().isAdmin }
  },
  template: '<div class="page"><button class="admin-action" :disabled="!isAdmin">Restart</button></div>',
})

const stubs = { Sidebar: true, CommandPalette: true, ShortcutOverlay: true, RangePicker: true }

async function mountShell(as: typeof ADMIN) {
  server.me = { status: 200, body: as }
  await useSession().loadSession()
  const wrapper = mountWithQuery(AppShell, { stubs, slots: { default: AdminPage }, attach: true })
  await flushPromises()
  sockets.at(-1)?.onopen?.()

  return wrapper
}

async function openPanel(tab: RuntimeTab) {
  openRuntimePanel({ kind: 'runtime', targetType: 'container', targetId: 'ctr-1', title: 'api.1', tab })
  await flushPromises()
  // The terminal is an async component, loaded on first open.
  await vi.dynamicImportSettled()
  await flushPromises()
}

// An ordinary request — any page's query — answered with a 401.
async function loseSignIn() {
  server.me = UNAUTHORIZED
  server.status = UNAUTHORIZED
  server.other = UNAUTHORIZED
  await apiFetch('/api/workloads').catch(() => undefined)
  await flushPromises()
}

// The operator signs back in elsewhere; the probe's next answer is the first to notice.
async function signBackIn(as: typeof ADMIN) {
  server.me = { status: 200, body: as }
  server.status = { status: 200, body: HEALTHY }
  server.other = OK
  refreshControllerStatus()
  await flushPromises()
}

describe('AppShell across a lost sign-in', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.stubGlobal('WebSocket', MockWebSocket)
    vi.stubGlobal('ResizeObserver', MockResizeObserver)
    vi.stubGlobal('localStorage', { getItem: () => null, setItem: () => undefined, removeItem: () => undefined })
    vi.stubGlobal('fetch', vi.fn((url: string) => Promise.resolve(serve(url))))
    window.sessionStorage.clear()
    sockets.length = 0
    tickets = 0
    server.status = { status: 200, body: HEALTHY }
    server.other = OK
    clearAuthRequired()
    recordRestSuccess()
    __resetRuntimePanel()
    useCommandPalette().close()
    logMocks.startContainerLogs.mockResolvedValue({ streamId: 'stream-1' })
    logMocks.renewLogStream.mockResolvedValue(undefined)
    logMocks.stopLogStream.mockResolvedValue(undefined)
    terminalMocks.useTerminalStream.mockReturnValue({ sendInput: vi.fn(), sendResize: vi.fn(), close: terminalMocks.close })
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('tears down an open terminal, the palette and the event stream, and refuses to reopen them', async () => {
    await mountShell(ADMIN)
    await openPanel('terminal')
    useCommandPalette().open()

    expect(terminalMocks.useTerminalStream).toHaveBeenCalled()
    expect(streamConnected.value).toBe(true)
    expect(useCommandPalette().isOpen.value).toBe(true)

    const socket = sockets.at(-1)!
    await loseSignIn()

    expect(isAuthRequired.value).toBe(true)
    expect(isRuntimePanelOpen.value).toBe(false)
    // Closing the terminal socket detaches; the PTY lives on for whoever owns it.
    expect(terminalMocks.close).toHaveBeenCalled()
    expect(terminalMocks.dispose).toHaveBeenCalled()
    expect(useCommandPalette().isOpen.value).toBe(false)
    expect(socket.close).toHaveBeenCalled()
    expect(streamConnected.value).toBe(false)

    useCommandPalette().open()
    useCommandPalette().toggle()
    await openPanel('terminal')

    expect(useCommandPalette().isOpen.value).toBe(false)
    expect(isRuntimePanelOpen.value).toBe(false)
    // Suspended, not backing off: no reconnect is scheduled and no socket opened.
    expect(isReconnecting.value).toBe(false)
    expect(sockets).toHaveLength(1)

    await signBackIn(ADMIN)
    sockets.at(-1)?.onopen?.()

    expect(isAuthRequired.value).toBe(false)
    expect(sockets).toHaveLength(2)
    expect(streamConnected.value).toBe(true)
    // Recovery reopens nothing the operator had open: they open it again, as whoever they now are.
    expect(isRuntimePanelOpen.value).toBe(false)
  })

  it('stops an open log stream', async () => {
    await mountShell(ADMIN)
    await openPanel('logs')

    expect(logMocks.startContainerLogs).toHaveBeenCalled()

    await loseSignIn()

    expect(isRuntimePanelOpen.value).toBe(false)
    expect(logMocks.stopLogStream).toHaveBeenCalled()
    expect(logMocks.stopLogStream.mock.calls[0]?.[0]).toBe('stream-1')
    expect(logMocks.unsubscribe).toHaveBeenCalled()
  })

  // The whole cycle without a remount: identity and role come back before the shell reopens.
  it('shows the auth state on a 401 and reopens as the new identity on the probe\'s next success', async () => {
    const wrapper = await mountShell(VIEWER)

    expect(wrapper.find('.topbar__name').text()).toBe('Ada Viewer')
    expect(wrapper.get('.admin-action').attributes('disabled')).toBeDefined()

    await loseSignIn()

    expect(wrapper.find('.page').exists()).toBe(false)
    expect(wrapper.text()).toContain('Sign-in required')
    expect(wrapper.find('.topbar__health-label').text()).toBe('Sign-in required')
    // Signed out is signed in as nobody: the chip says so, and keeps no name or role from before.
    expect(wrapper.find('.topbar__name').text()).toBe('Not signed in')
    expect(wrapper.find('.topbar__role').text()).toBe('')

    await signBackIn(ADMIN)

    expect(wrapper.find('.page').exists()).toBe(true)
    expect(wrapper.find('.topbar__name').text()).toBe('Ada Admin')
    expect(wrapper.get('.admin-action').attributes('disabled')).toBeUndefined()
  })
})
