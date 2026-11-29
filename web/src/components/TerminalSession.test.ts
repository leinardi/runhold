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

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { LogOut } from '@lucide/vue'
import TerminalSession from './TerminalSession.vue'
import { makeTestI18n } from '@/test/i18n'
import { COMPACT_QUERY } from '@/composables/useMediaQuery'
import type { TerminalStreamHandlers } from '@/composables/useTerminalStream'

const streamMocks = vi.hoisted(() => ({
  useTerminalStream: vi.fn(),
  close: vi.fn(),
  sendInput: vi.fn(),
  sendResize: vi.fn(),
}))

vi.mock('@/composables/useTerminalStream', () => ({
  useTerminalStream: streamMocks.useTerminalStream,
}))

const sessionMocks = vi.hoisted(() => {
  return {
    user: null as { subject: string; displayName: string; role: string; source: string } | null,
    pending: false,
    loadSession: vi.fn(),
  }
})

vi.mock('@/composables/useSession', async () => {
  const { ref, computed } = await import('vue')
  const user = ref(sessionMocks.user)
  const isSessionPending = ref(sessionMocks.pending)

  return {
    useSession: () => {
      // The refs follow the hoisted fixture so a test can change identity between mounts, and
      // loadSession() re-reads it the way a real revalidation would.
      user.value = sessionMocks.user
      isSessionPending.value = sessionMocks.pending

      return {
        user,
        isSessionPending,
        isAdmin: computed(() => user.value?.role === 'admin'),
        userInitials: () => 'ad',
        loadSession: vi.fn(async () => {
          await sessionMocks.loadSession()
          user.value = sessionMocks.user
        }),
      }
    },
  }
})

const mutationMocks = vi.hoisted(() => ({ endTerminalSession: vi.fn() }))

vi.mock('@/api/mutations', () => ({ endTerminalSession: mutationMocks.endTerminalSession }))

const toastMocks = await vi.hoisted(async () => {
  const { toastSpies } = await import('@/test/mocks')
  return toastSpies()
})

vi.mock('@/composables/useToast', () => ({
  useToast: () => ({ success: toastMocks.success, error: toastMocks.error }),
}))

const xtermMocks = vi.hoisted(() => ({
  write: vi.fn(),
  open: vi.fn(),
  dispose: vi.fn(),
  loadAddon: vi.fn(),
  onData: vi.fn(),
  reset: vi.fn(),
  focus: vi.fn(),
  fit: vi.fn(),
}))

vi.mock('@xterm/xterm', () => ({
  // Must be a real `function` (not an arrow function) so `new Terminal(...)` in the component
  // works — arrow functions can never be constructors.
  Terminal: vi.fn().mockImplementation(function TerminalMock() {
    return {
      cols: 80,
      rows: 24,
      open: xtermMocks.open,
      write: xtermMocks.write,
      dispose: xtermMocks.dispose,
      loadAddon: xtermMocks.loadAddon,
      onData: xtermMocks.onData,
      reset: xtermMocks.reset,
      focus: xtermMocks.focus,
    }
  }),
}))

vi.mock('@xterm/addon-fit', () => ({
  FitAddon: vi.fn().mockImplementation(function FitAddonMock() {
    return { fit: xtermMocks.fit }
  }),
}))

vi.mock('@xterm/xterm/css/xterm.css', () => ({}))

class MockResizeObserver {
  observe = vi.fn()
  disconnect = vi.fn()
}

let lastHandlers: TerminalStreamHandlers | null = null

const ADMIN = { subject: 'admin', displayName: 'Admin', role: 'admin', source: 'local_admin' }

function attachInfo(overrides: Partial<{
  sessionId: string
  attachmentId: string
  shell: string
  tried: { path: string; found: boolean }[]
  custom: boolean
  idleTimeoutMs: number
  replayTruncated: boolean
}> = {}) {
  return {
    sessionId: 'sess-1',
    attachmentId: 'att-1',
    shell: '/bin/bash',
    idleTimeoutMs: 1_800_000,
    ...overrides,
  }
}

function storageKeyFor(containerId: string): string {
  return `runhold.terminal.session:${ADMIN.source}:${ADMIN.subject}:${containerId}`
}

function lastParams(): Record<string, unknown> {
  const calls = streamMocks.useTerminalStream.mock.calls
  return calls[calls.length - 1][0] as Record<string, unknown>
}

function mountSession() {
  return mount(TerminalSession, {
    props: { containerId: 'ctr-1' },
    global: { plugins: [makeTestI18n()] },
    attachTo: document.body,
  })
}

describe('TerminalSession', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.stubGlobal('ResizeObserver', MockResizeObserver)
    window.sessionStorage.clear()
    sessionMocks.user = ADMIN
    sessionMocks.pending = false
    lastHandlers = null
    streamMocks.useTerminalStream.mockImplementation((_params: unknown, handlers: TerminalStreamHandlers) => {
      lastHandlers = handlers
      return { sendInput: streamMocks.sendInput, sendResize: streamMocks.sendResize, close: streamMocks.close }
    })
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('connects on mount with the container id', () => {
    mountSession()
    expect(streamMocks.useTerminalStream).toHaveBeenCalledTimes(1)
    const [params] = streamMocks.useTerminalStream.mock.calls[0] as [{ containerId: string; cmd?: string }]
    expect(params.containerId).toBe('ctr-1')
    expect(params.cmd).toBeUndefined()
  })

  it('shows the connecting state before the session starts', async () => {
    const wrapper = mountSession()
    await wrapper.vm.$nextTick()
    expect(wrapper.text()).toContain('Connecting')
  })

  it('writes stdout bytes to the terminal once running', async () => {
    const wrapper = mountSession()
    lastHandlers!.onStarted(attachInfo())
    await wrapper.vm.$nextTick()
    expect(wrapper.find('.sess-shell .path').text()).toBe('/bin/bash')

    const bytes = new TextEncoder().encode('hello')
    lastHandlers!.onStdout(bytes)
    expect(xtermMocks.write).toHaveBeenCalledWith(bytes)
  })

  // The operator opened a terminal to type into it: the keyboard goes there without a click.
  it('focuses the terminal once a fresh session has started', async () => {
    const wrapper = mountSession()
    xtermMocks.focus.mockClear()

    lastHandlers!.onStarted(attachInfo())
    await wrapper.vm.$nextTick()

    expect(xtermMocks.focus).toHaveBeenCalled()
  })

  it('forwards xterm keystrokes as stdin only while running', () => {
    mountSession()
    const onDataCb = xtermMocks.onData.mock.calls[0][0] as (data: string) => void

    onDataCb('a')
    expect(streamMocks.sendInput).not.toHaveBeenCalled()

    lastHandlers!.onStarted(attachInfo({ shell: '/bin/sh' }))
    onDataCb('a')
    expect(streamMocks.sendInput).toHaveBeenCalledWith(new TextEncoder().encode('a'))
  })

  it('shows the exit state with a New session retry action', async () => {
    const wrapper = mountSession()
    lastHandlers!.onExit(1, 'eof')
    await wrapper.vm.$nextTick()

    expect(wrapper.text()).toContain('exited (1)')
    const retryBtn = wrapper.findAll('button').find((b) => b.text().includes('New session'))
    expect(retryBtn).toBeTruthy()

    streamMocks.useTerminalStream.mockClear()
    await retryBtn!.trigger('click')
    expect(streamMocks.useTerminalStream).toHaveBeenCalledTimes(1)
  })

  it('lists every probed candidate when no shell could be attached', async () => {
    const wrapper = mountSession()
    lastHandlers!.onError('shell_not_found', 'tried /bin/bash, /bin/sh: no shell found', [
      { path: '/bin/bash', found: false },
      { path: '/bin/sh', found: false },
    ])
    await wrapper.vm.$nextTick()

    expect(wrapper.text()).toContain('No shell could be attached')
    const rows = wrapper.findAll('.probe-list li')
    expect(rows.map((row) => row.find('.p').text())).toEqual(['/bin/bash', '/bin/sh'])
    expect(rows.every((row) => row.text().includes('shell not found'))).toBe(true)
    // The list replaces the raw message rather than repeating it.
    expect(wrapper.text()).not.toContain('tried /bin/bash, /bin/sh: no shell found')

    await wrapper.find('#sess-cmd-recover').setValue('/busybox/sh')

    streamMocks.useTerminalStream.mockClear()
    await wrapper.find('form.sess-recover').trigger('submit')

    // Nothing is attached, so there is nothing to end first.
    expect(mutationMocks.endTerminalSession).not.toHaveBeenCalled()
    expect(streamMocks.useTerminalStream).toHaveBeenCalledTimes(1)
    expect(lastParams().cmd).toBe('/busybox/sh')
  })

  it('falls back to the message when the agent sent no probe trace', async () => {
    const wrapper = mountSession()
    lastHandlers!.onError('shell_not_found', 'tried /bin/bash, /bin/sh: no shell found')
    await wrapper.vm.$nextTick()

    expect(wrapper.find('.probe-list').exists()).toBe(false)
    expect(wrapper.text()).toContain('tried /bin/bash, /bin/sh: no shell found')
  })

  it('shows a generic error state for non-shell_not_found errors', async () => {
    const wrapper = mountSession()
    lastHandlers!.onError('internal', 'failed to start terminal session')
    await wrapper.vm.$nextTick()

    expect(wrapper.text()).toContain('failed to start terminal session')
    expect(wrapper.findAll('button').some((b) => b.text().includes('Retry'))).toBe(true)
  })

  it('closes the stream on unmount', () => {
    const wrapper = mountSession()
    wrapper.unmount()
    expect(streamMocks.close).toHaveBeenCalled()
  })
})

// A session outlives the socket that opened it, so everything below is about which connection a
// callback belongs to and what the browser is allowed to do on its own.
describe('TerminalSession resume', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.stubGlobal('ResizeObserver', MockResizeObserver)
    window.sessionStorage.clear()
    sessionMocks.user = ADMIN
    sessionMocks.pending = false
    lastHandlers = null
    streamMocks.useTerminalStream.mockImplementation((_params: unknown, handlers: TerminalStreamHandlers) => {
      lastHandlers = handlers
      return { sendInput: streamMocks.sendInput, sendResize: streamMocks.sendResize, close: streamMocks.close }
    })
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    vi.useRealTimers()
  })

  async function running(wrapper: ReturnType<typeof mountSession>) {
    lastHandlers!.onStarted(attachInfo())
    await wrapper.vm.$nextTick()

    return lastHandlers!
  }

  // The gate exists because storage is keyed by identity: reading it before /api/me has answered
  // could offer one operator a session belonging to another.
  it('opens no socket while identity is still pending', async () => {
    sessionMocks.pending = true

    const wrapper = mountSession()
    await wrapper.vm.$nextTick()

    expect(streamMocks.useTerminalStream).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('Checking your session')
  })

  it('asks for sign-in instead of connecting when there is no identity', async () => {
    sessionMocks.user = null

    const wrapper = mountSession()
    await wrapper.vm.$nextTick()

    expect(streamMocks.useTerminalStream).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('Sign in again')
  })

  it('keys remembered sessions per identity', async () => {
    const first = mountSession()
    await running(first)
    first.unmount()

    sessionMocks.user = { ...ADMIN, subject: 'someone-else' }

    const second = mountSession()
    await second.vm.$nextTick()

    // A different identity sees no remembered session, so it starts one rather than being offered
    // a session it could not attach to.
    expect(lastParams().containerId).toBe('ctr-1')
    expect(lastParams().sessionId).toBeUndefined()
  })

  // Losing the sign-in unmounts the terminal; recovery may come back as anyone. Only the identity
  // that started the session is offered it again.
  it('offers the resume after recovery only to the same identity', async () => {
    const before = mountSession()
    await running(before)
    before.unmount()

    sessionMocks.user = { ...ADMIN, subject: 'someone-else', source: 'reverse_proxy' }
    const other = mountSession()
    await other.vm.$nextTick()

    expect(other.text()).not.toContain('Session still running')
    expect(lastParams().sessionId).toBeUndefined()
    other.unmount()

    sessionMocks.user = ADMIN
    streamMocks.useTerminalStream.mockClear()
    const same = mountSession()
    await same.vm.$nextTick()

    expect(streamMocks.useTerminalStream).not.toHaveBeenCalled()
    expect(same.text()).toContain('Session still running')
  })

  // Deliberately not an automatic attach: the remembered ID may belong to a session another tab is
  // using now, and taking it without asking is how two tabs fight over one PTY.
  it('prompts rather than auto-attaching to a remembered session', async () => {
    const first = mountSession()
    await running(first)
    first.unmount()

    streamMocks.useTerminalStream.mockClear()

    const second = mountSession()
    await second.vm.$nextTick()

    expect(streamMocks.useTerminalStream).not.toHaveBeenCalled()
    expect(second.text()).toContain('Session still running')

    const resume = second.findAll('button').find((b) => b.text().includes('Resume'))
    await resume!.trigger('click')

    expect(lastParams()).toMatchObject({
      sessionId: 'sess-1',
      previousAttachmentId: 'att-1',
      takeover: true,
    })
  })

  it('focuses the terminal when a remembered session is resumed', async () => {
    const first = mountSession()
    await running(first)
    first.unmount()

    const second = mountSession()
    await second.vm.$nextTick()
    xtermMocks.focus.mockClear()

    const resume = second.findAll('button').find((b) => b.text().includes('Resume'))
    await resume!.trigger('click')
    expect(xtermMocks.focus).toHaveBeenCalled()

    xtermMocks.focus.mockClear()
    lastHandlers!.onAttached(attachInfo({ attachmentId: 'att-2' }))
    await second.vm.$nextTick()

    expect(xtermMocks.focus).toHaveBeenCalled()
  })

  // A dropped socket reconnects in the background, possibly while the operator types somewhere
  // else. Taking the keyboard then would send their next keystrokes into the shell.
  it('does not take focus when a scheduled reconnect attaches', async () => {
    vi.useFakeTimers()

    const wrapper = mountSession()
    await running(wrapper)

    lastHandlers!.onClose()
    await vi.advanceTimersByTimeAsync(1000)
    expect(lastParams()).toMatchObject({ sessionId: 'sess-1' })

    xtermMocks.focus.mockClear()
    lastHandlers!.onAttached(attachInfo({ attachmentId: 'att-2' }))
    await wrapper.vm.$nextTick()

    expect(wrapper.text()).toContain('live')
    expect(xtermMocks.focus).not.toHaveBeenCalled()
  })

  it('retries three times with the previous attachment, then offers the manual prompt', async () => {
    vi.useFakeTimers()

    const wrapper = mountSession()
    await running(wrapper)

    for (const [attempt, delay] of [[1, 1000], [2, 2000], [3, 4000]] as const) {
      streamMocks.useTerminalStream.mockClear()

      lastHandlers!.onClose()
      await vi.advanceTimersByTimeAsync(0)
      await wrapper.vm.$nextTick()

      expect(wrapper.text()).toContain('reconnecting')
      expect(streamMocks.useTerminalStream).not.toHaveBeenCalled()

      await vi.advanceTimersByTimeAsync(delay)

      expect(streamMocks.useTerminalStream, `attempt ${attempt}`).toHaveBeenCalledTimes(1)
      expect(lastParams()).toMatchObject({ sessionId: 'sess-1', previousAttachmentId: 'att-1' })
      expect(lastParams().takeover).toBeUndefined()
    }

    streamMocks.useTerminalStream.mockClear()

    lastHandlers!.onClose()
    await vi.advanceTimersByTimeAsync(10_000)
    await wrapper.vm.$nextTick()

    expect(streamMocks.useTerminalStream).not.toHaveBeenCalled()
    expect(wrapper.findAll('button').some((b) => b.text().includes('Resume here'))).toBe(true)
  })

  // A reconnect loop against an expired token is a loop that cannot succeed.
  it('stops retrying and asks for sign-in when identity is gone', async () => {
    vi.useFakeTimers()

    const wrapper = mountSession()
    const handlers = await running(wrapper)

    sessionMocks.user = null
    streamMocks.useTerminalStream.mockClear()

    handlers.onClose()
    await vi.advanceTimersByTimeAsync(10_000)
    await wrapper.vm.$nextTick()

    expect(streamMocks.useTerminalStream).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('Sign in again')
  })

  it('reports the admin requirement when an initial connection fails for a viewer', async () => {
    sessionMocks.user = { ...ADMIN, role: 'viewer' }

    const wrapper = mountSession()
    await wrapper.vm.$nextTick()

    lastHandlers!.onClose()
    await vi.waitFor(() => expect(wrapper.text()).toContain('Admin role required'))
  })

  // A close after a definitive frame is the socket finishing, not a drop worth reconnecting.
  it('ignores a close that follows an exit', async () => {
    vi.useFakeTimers()

    const wrapper = mountSession()
    const handlers = await running(wrapper)

    handlers.onExit(0, 'eof')
    streamMocks.useTerminalStream.mockClear()

    handlers.onClose()
    await vi.advanceTimersByTimeAsync(10_000)
    await wrapper.vm.$nextTick()

    expect(streamMocks.useTerminalStream).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('session exited')
  })

  it('ignores callbacks from a superseded connection', async () => {
    const wrapper = mountSession()
    const stale = await running(wrapper)

    // Start a new session; the old socket's callbacks must not drive the new one's state.
    const newSessionBtn = wrapper.findAll('button').find((b) => b.text().includes('End session'))
    expect(newSessionBtn).toBeTruthy()

    lastHandlers!.onExit(0, 'eof')
    await wrapper.vm.$nextTick()

    const retry = wrapper.findAll('button').find((b) => b.text().includes('New session'))
    await retry!.trigger('click')
    await wrapper.vm.$nextTick()

    stale.onError('internal', 'from the old socket')
    stale.onExit(9, 'eof')
    await wrapper.vm.$nextTick()

    expect(wrapper.text()).not.toContain('from the old socket')
  })

  // A displaced or slow attachment is told through an exit frame, not an error frame — the server
  // records it as a control event on that attachment's stream. The session is still alive, so the
  // remembered ID has to survive.
  it.each([
    ['superseded', 'Resumed in another tab'],
    ['slow_client', 'stopped reading'],
  ])('treats exit{%s} as a detach and keeps the session resumable', async (reason, message) => {
    vi.useFakeTimers()

    const wrapper = mountSession()
    const handlers = await running(wrapper)

    streamMocks.useTerminalStream.mockClear()

    handlers.onExit(null, reason)
    handlers.onClose()
    await vi.advanceTimersByTimeAsync(10_000)
    await wrapper.vm.$nextTick()

    expect(streamMocks.useTerminalStream).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain(message)
    expect(wrapper.text()).not.toContain('session exited')

    // The session outlived this attachment, so the tab that lost it can still come back to it —
    // but the attachment it lost is not worth remembering: the server would answer it with the
    // abort reason before considering the takeover.
    const stored = window.sessionStorage.getItem(storageKeyFor('ctr-1'))
    expect(stored).toContain('sess-1')
    expect(JSON.parse(stored!)).toMatchObject({ sessionId: 'sess-1', attachmentId: '' })

    const resumeHere = wrapper.findAll('button').find((b) => b.text().includes('Resume here'))
    await resumeHere!.trigger('click')

    expect(lastParams()).toMatchObject({ sessionId: 'sess-1', takeover: true })
    // The server answers an attach naming an aborted attachment with the abort reason, before it
    // considers the takeover — sending it back would make this button loop.
    expect(lastParams().previousAttachmentId).toBeUndefined()
  })

  it('shows a manual prompt for already_attached and never auto-retries', async () => {
    vi.useFakeTimers()

    const wrapper = mountSession()
    const handlers = await running(wrapper)

    streamMocks.useTerminalStream.mockClear()

    handlers.onError('already_attached', 'server message')
    handlers.onClose()
    await vi.advanceTimersByTimeAsync(10_000)
    await wrapper.vm.$nextTick()

    expect(streamMocks.useTerminalStream).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('attached in another tab')

    const resumeHere = wrapper.findAll('button').find((b) => b.text().includes('Resume here'))
    await resumeHere!.trigger('click')

    expect(lastParams()).toMatchObject({ sessionId: 'sess-1', takeover: true })
  })

  it('forgets a session the server no longer knows about', async () => {
    const wrapper = mountSession()
    const handlers = await running(wrapper)

    handlers.onError('session_not_found', 'gone')
    await wrapper.vm.$nextTick()

    // Nothing to resume: offering it would only fail again.
    expect(wrapper.findAll('button').some((b) => b.text().includes('Resume here'))).toBe(false)
    expect(wrapper.findAll('button').some((b) => b.text().includes('New session'))).toBe(true)

    wrapper.unmount()

    streamMocks.useTerminalStream.mockClear()

    const second = mountSession()
    await second.vm.$nextTick()

    // No prompt: a remembered ID that the server has forgotten is worse than none.
    expect(second.text()).not.toContain('Session still running')
    expect(lastParams().containerId).toBe('ctr-1')
  })

  it('reports discarded replay and dropped input without ending the session', async () => {
    const wrapper = mountSession()
    await wrapper.vm.$nextTick()

    lastHandlers!.onAttached(attachInfo({ attachmentId: 'att-2', replayTruncated: true }))
    await wrapper.vm.$nextTick()

    expect(wrapper.text()).toContain('Earlier output discarded')

    lastHandlers!.onError('input_dropped', 'saturated')
    await wrapper.vm.$nextTick()

    expect(wrapper.text()).toContain('Input dropped')
    // Still live: a dropped chunk is a notice about one write, not about the session.
    expect(wrapper.text()).toContain('session live')
  })

  // A tab that unmounts mid-reconnect must not come back to life: the socket a late timer opened
  // would attach the session and block the next reopen until the server's read deadline.
  it('schedules no retry after unmount', async () => {
    vi.useFakeTimers()

    const wrapper = mountSession()
    const handlers = await running(wrapper)

    streamMocks.useTerminalStream.mockClear()

    handlers.onClose()
    wrapper.unmount()

    await vi.advanceTimersByTimeAsync(10_000)

    expect(streamMocks.useTerminalStream).not.toHaveBeenCalled()
  })

  // The server's exit frame may never arrive — a forced closure tears the writer out mid-write,
  // which is exactly the situation an operator reaches for End in. The 204 is what the copy rests
  // on, so the tab settles on that rather than on a frame it may never see.
  it('settles a live tab on the end response, not on an exit frame', async () => {
    vi.useFakeTimers()
    mutationMocks.endTerminalSession.mockResolvedValueOnce(undefined)

    const wrapper = mountSession()
    const handlers = await running(wrapper)

    const endBtn = wrapper.findAll('button').find((b) => b.text().includes('End session'))
    await endBtn!.trigger('click')
    await wrapper.vm.$nextTick()

    wrapper.findComponent({ name: 'TerminalEndDialog' }).vm.$emit('confirm')
    await vi.waitFor(() => expect(wrapper.text()).toContain('session ended by an operator'))

    streamMocks.useTerminalStream.mockClear()

    // The socket closes with no exit frame behind it.
    handlers.onClose()
    await vi.advanceTimersByTimeAsync(10_000)
    await wrapper.vm.$nextTick()

    expect(streamMocks.useTerminalStream).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('session ended by an operator')
    expect(wrapper.text()).not.toContain('session live')
  })

  // QA-180: End session goes with the session it ends, and focus with it; New session takes its
  // place, so focus goes there rather than to body.
  it('gives focus to New session once the session has ended', async () => {
    let answer: () => void = () => {}
    mutationMocks.endTerminalSession.mockImplementationOnce(() => new Promise<void>((resolve) => { answer = resolve }))
    const wrapper = mountSession()
    await running(wrapper)

    const endBtn = wrapper.findAll('button').find((b) => b.text().includes('End session'))!
    await endBtn.trigger('click')
    await wrapper.vm.$nextTick()
    wrapper.findComponent({ name: 'TerminalEndDialog' }).vm.$emit('confirm')
    await flushPromises()
    // The control focus was on goes with the session; the browser drops focus on body.
    await new Promise((resolve) => setTimeout(resolve, 0))
    ;(document.activeElement as HTMLElement | null)?.blur()
    expect(document.activeElement).toBe(document.body)
    answer()

    await vi.waitFor(() => expect(wrapper.text()).toContain('session ended by an operator'))
    await vi.waitFor(() => {
      expect(document.activeElement?.tagName).toBe('BUTTON')
      expect(document.activeElement?.textContent?.trim()).toBe('New session')
    })
    wrapper.unmount()
  })

  // The same account Settings → Terminal gives for the same action: consequences on the Runhold side.
  it('confirms an end as consequences, with the steps and the Runhold scope line', async () => {
    const wrapper = mountSession()
    await running(wrapper)

    await wrapper.findAll('button').find((b) => b.text().includes('End session'))!.trigger('click')
    await wrapper.vm.$nextTick()

    const dialog = wrapper.findComponent({ name: 'ConfirmDialog' })
    expect(dialog.props('kind')).toBe('danger')
    expect(dialog.props('wide')).toBe(true)
    expect(dialog.props('icon')).toBe(LogOut)
    expect(dialog.props('scope')).toBe('runhold')
    expect(dialog.props('preflight')).toBeNull()

    const steps = dialog.props('steps') as Array<{ lead?: string; text: string }>
    expect(steps.map((step) => step.lead)).toEqual([
      'The Runhold session ends, and so does its shell.',
      'Declared configuration is untouched.',
      undefined,
    ])
    expect(steps[0].text).toContain('may keep running')
  })

  // Ending while a revalidation is in flight must stick: a retry scheduled after the await would
  // reconnect the session that was just ended and drag the UI off the screen saying so.
  it('does not reconnect after the session is ended mid-revalidation', async () => {
    vi.useFakeTimers()

    let releaseIdentity: () => void = () => {}
    sessionMocks.loadSession.mockImplementationOnce(
      () => new Promise<void>((resolve) => { releaseIdentity = resolve }),
    )
    mutationMocks.endTerminalSession.mockResolvedValueOnce(undefined)

    const wrapper = mountSession()
    const handlers = await running(wrapper)

    handlers.onClose()
    await vi.advanceTimersByTimeAsync(0)

    streamMocks.useTerminalStream.mockClear()

    const endBtn = wrapper.findAll('button').find((b) => b.text().includes('End session'))
    await endBtn!.trigger('click')
    await wrapper.vm.$nextTick()

    wrapper.findComponent({ name: 'TerminalEndDialog' }).vm.$emit('confirm')

    // Waited for the end to have settled the tab, not merely to have been requested: releasing the
    // revalidation before that would be testing a different race than the one this pins.
    await vi.waitFor(() => expect(wrapper.text()).toContain('session ended by an operator'))

    releaseIdentity()
    await vi.advanceTimersByTimeAsync(10_000)
    await wrapper.vm.$nextTick()

    expect(streamMocks.useTerminalStream).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('session ended by an operator')
  })

  // Ending from a detached tab has no socket to hear the server's exit frame, so the tab has to
  // settle itself rather than keep offering to resume what it just ended.
  it('settles a detached tab after an explicit end', async () => {
    vi.useFakeTimers()
    mutationMocks.endTerminalSession.mockResolvedValueOnce(undefined)

    const wrapper = mountSession()
    const handlers = await running(wrapper)

    handlers.onExit(null, 'superseded')
    await wrapper.vm.$nextTick()

    const endBtn = wrapper.findAll('button').find((b) => b.text().includes('End session'))
    await endBtn!.trigger('click')
    await wrapper.vm.$nextTick()

    wrapper.findComponent({ name: 'TerminalEndDialog' }).vm.$emit('confirm')

    await vi.waitFor(() => expect(mutationMocks.endTerminalSession).toHaveBeenCalledWith('sess-1'))
    await vi.advanceTimersByTimeAsync(0)
    await wrapper.vm.$nextTick()

    expect(wrapper.text()).toContain('session ended by an operator')
    expect(wrapper.findAll('button').some((b) => b.text().includes('Resume here'))).toBe(false)
    expect(window.sessionStorage.getItem(storageKeyFor('ctr-1'))).toBeNull()
  })

  it('clears the dropped-input notice on its own', async () => {
    vi.useFakeTimers()

    const wrapper = mountSession()
    const handlers = await running(wrapper)

    handlers.onError('input_dropped', 'saturated')
    await wrapper.vm.$nextTick()
    expect(wrapper.text()).toContain('Input dropped')

    await vi.advanceTimersByTimeAsync(10_000)
    await wrapper.vm.$nextTick()

    expect(wrapper.text()).not.toContain('Input dropped')
    expect(wrapper.text()).toContain('session live')
  })

  // A pending retry belongs to the session it was scheduled for. If the operator starts a new one
  // in the meantime, the timer must not reconnect the old session over the top of it.
  it('drops a pending retry when the operator starts a new session', async () => {
    vi.useFakeTimers()

    const wrapper = mountSession()
    const handlers = await running(wrapper)

    handlers.onClose()
    await vi.advanceTimersByTimeAsync(0)
    await wrapper.vm.$nextTick()

    expect(wrapper.text()).toContain('reconnecting')

    streamMocks.useTerminalStream.mockClear()

    // Explicitly starting a fresh session while the retry is pending.
    handlers.onExit(0, 'eof')
    await wrapper.vm.$nextTick()

    const retry = wrapper.findAll('button').find((b) => b.text().includes('New session'))
    await retry!.trigger('click')
    await wrapper.vm.$nextTick()

    expect(streamMocks.useTerminalStream).toHaveBeenCalledTimes(1)
    expect(lastParams().containerId).toBe('ctr-1')

    await vi.advanceTimersByTimeAsync(10_000)

    // Only the fresh start: the pending retry for the old session never ran.
    expect(streamMocks.useTerminalStream).toHaveBeenCalledTimes(1)
  })

  it('ends the session through the confirm dialog', async () => {
    mutationMocks.endTerminalSession.mockResolvedValueOnce(undefined)

    const wrapper = mountSession()
    await running(wrapper)

    const endBtn = wrapper.findAll('button').find((b) => b.text().includes('End session'))
    await endBtn!.trigger('click')
    await wrapper.vm.$nextTick()

    wrapper.findComponent({ name: 'TerminalEndDialog' }).vm.$emit('confirm')
    await vi.waitFor(() => expect(mutationMocks.endTerminalSession).toHaveBeenCalledWith('sess-1'))
    await vi.waitFor(() => expect(toastMocks.success).toHaveBeenCalled())
  })

  describe('shell read-out and override', () => {
    function buttonNamed(wrapper: ReturnType<typeof mountSession>, label: string) {
      return wrapper.findAll('button').find((b) => b.text().includes(label))
    }

    async function openOverride(wrapper: ReturnType<typeof mountSession>, cmd: string) {
      await buttonNamed(wrapper, 'Override')!.trigger('click')
      await wrapper.find('#sess-cmd').setValue(cmd)
    }

    it('reads out an auto-detected shell with its probe trace', async () => {
      const wrapper = mountSession()
      lastHandlers!.onStarted(attachInfo({
        shell: '/bin/sh',
        tried: [
          { path: '/bin/bash', found: false },
          { path: '/bin/sh', found: true },
        ],
      }))
      await wrapper.vm.$nextTick()

      const readOut = wrapper.find('.sess-shell')
      expect(readOut.find('.path').text()).toBe('/bin/sh')
      expect(readOut.find('.how').text()).toBe('auto-detected')
      expect(readOut.attributes('title')).toBe(
        'Probed in policy order — /bin/bash (shell not found), /bin/sh (found)',
      )
      expect(buttonNamed(wrapper, 'Use auto-detected')).toBeUndefined()
    })

    it('reads out a custom command as custom', async () => {
      const wrapper = mountSession()
      lastHandlers!.onStarted(attachInfo({ shell: '/bin/ash', custom: true }))
      await wrapper.vm.$nextTick()

      expect(wrapper.find('.sess-shell .how').text()).toBe('custom')
      expect(wrapper.find('.sess-shell .how').classes()).toContain('custom')
      expect(buttonNamed(wrapper, 'Change command')).toBeTruthy()
    })

    it('ends the live session before starting one with the override command', async () => {
      mutationMocks.endTerminalSession.mockResolvedValueOnce(undefined)

      const wrapper = mountSession()
      await running(wrapper)
      await openOverride(wrapper, '/bin/sh')

      streamMocks.useTerminalStream.mockClear()
      await wrapper.find('form.sess-override').trigger('submit')

      await vi.waitFor(() => expect(streamMocks.useTerminalStream).toHaveBeenCalledTimes(1))
      expect(mutationMocks.endTerminalSession).toHaveBeenCalledWith('sess-1')
      expect(mutationMocks.endTerminalSession.mock.invocationCallOrder[0]).toBeLessThan(
        streamMocks.useTerminalStream.mock.invocationCallOrder[0],
      )
      expect(lastParams().cmd).toBe('/bin/sh')
      expect(lastParams().sessionId).toBeUndefined()
    })

    it('keeps the live session and the draft when the end fails', async () => {
      mutationMocks.endTerminalSession.mockRejectedValueOnce(new Error('boom'))

      const wrapper = mountSession()
      await running(wrapper)
      await openOverride(wrapper, '/bin/zsh')

      streamMocks.useTerminalStream.mockClear()
      await wrapper.find('form.sess-override').trigger('submit')

      await vi.waitFor(() => expect(toastMocks.error).toHaveBeenCalled())
      await wrapper.vm.$nextTick()

      expect(streamMocks.useTerminalStream).not.toHaveBeenCalled()
      expect(wrapper.text()).toContain('session live')
      expect((wrapper.find('#sess-cmd').element as HTMLInputElement).value).toBe('/bin/zsh')
    })

    it('returns to the probed shell with no command from a custom session', async () => {
      mutationMocks.endTerminalSession.mockResolvedValueOnce(undefined)

      const wrapper = mountSession()
      // A custom start carries no trace: the button must not depend on one.
      lastHandlers!.onStarted(attachInfo({ shell: '/bin/ash', custom: true }))
      await wrapper.vm.$nextTick()

      streamMocks.useTerminalStream.mockClear()
      await buttonNamed(wrapper, 'Use auto-detected')!.trigger('click')

      await vi.waitFor(() => expect(streamMocks.useTerminalStream).toHaveBeenCalledTimes(1))
      expect(mutationMocks.endTerminalSession).toHaveBeenCalledWith('sess-1')
      expect(lastParams().cmd).toBeUndefined()
      expect(lastParams().containerId).toBe('ctr-1')
    })

    it('still offers the probed shell after resuming a custom session', async () => {
      const wrapper = mountSession()
      lastHandlers!.onAttached(attachInfo({ shell: '/bin/ash', custom: true, replayTruncated: false }))
      await wrapper.vm.$nextTick()

      expect(wrapper.find('.sess-shell .how').text()).toBe('custom')
      expect(buttonNamed(wrapper, 'Use auto-detected')).toBeTruthy()
    })
  })

  // QA-120: a session resumed from memory can land detached (attached in another tab) without the
  // server re-sending its timeout. The bar then reads the timeout remembered with the session, and
  // with none remembered (an entry from before it was stored) it says nothing rather than "no idle
  // timeout".
  async function resumeIntoAnotherTab(wrapper: ReturnType<typeof mountSession>) {
    await wrapper.vm.$nextTick()
    await wrapper.findAll('button').find((b) => b.text().includes('Resume'))!.trigger('click')
    lastHandlers!.onError('already_attached', 'server message')
    lastHandlers!.onClose()
    await wrapper.vm.$nextTick()
    expect(wrapper.text()).toContain('attached in another tab')
  }

  it('shows a remembered session\'s idle timeout when it resumes detached', async () => {
    const first = mountSession()
    await running(first)
    first.unmount()

    const second = mountSession()
    await resumeIntoAnotherTab(second)

    expect(second.text()).toContain('idle timeout 30m · resumable')
  })

  it('shows no idle-timeout label while the timeout is unknown', async () => {
    window.sessionStorage.setItem(storageKeyFor('ctr-1'), JSON.stringify({ sessionId: 'sess-old', attachmentId: 'att-old' }))
    const wrapper = mountSession()
    await resumeIntoAnotherTab(wrapper)

    expect(wrapper.text()).not.toContain('idle timeout')
  })

  it('shows no idle-timeout label for a session that never started', async () => {
    const wrapper = mountSession()
    lastHandlers!.onError('internal', 'failed to start terminal session')
    await wrapper.vm.$nextTick()

    expect(wrapper.text()).toContain('failed to start terminal session')
    expect(wrapper.text()).not.toContain('idle timeout')
  })

  // The remembered timeout belongs to the remembered session: a new session started instead, which
  // then fails, never ran, and a resume the server refuses as gone has nothing left to time out.
  it('drops the remembered timeout when a new session is started instead and fails', async () => {
    const first = mountSession()
    await running(first)
    first.unmount()

    const second = mountSession()
    await second.vm.$nextTick()
    await second.findAll('button').find((b) => b.text().includes('New session'))!.trigger('click')
    lastHandlers!.onError('internal', 'failed to start terminal session')
    await second.vm.$nextTick()

    expect(second.text()).toContain('failed to start terminal session')
    expect(second.text()).not.toContain('idle timeout')
  })

  it('drops the remembered timeout when the server no longer knows the resumed session', async () => {
    const first = mountSession()
    await running(first)
    first.unmount()

    const second = mountSession()
    await second.vm.$nextTick()
    await second.findAll('button').find((b) => b.text().includes('Resume'))!.trigger('click')
    lastHandlers!.onError('session_not_found', 'gone')
    await second.vm.$nextTick()

    expect(second.text()).not.toContain('idle timeout')
  })

  it('shows the idle timeout the server reported', async () => {
    const wrapper = mountSession()
    await running(wrapper)

    expect(wrapper.text()).toContain('idle timeout 30m · resumable')

    lastHandlers!.onAttached(attachInfo({ idleTimeoutMs: 0 }))
    await wrapper.vm.$nextTick()

    expect(wrapper.text()).toContain('no idle timeout')
  })
})

// viewports.md: "xterm.js terminal: full-screen sheet on mobile; on-screen toolbar exposes Esc, Tab,
// Ctrl, arrow keys". A soft keyboard has none of them, and a shell without Esc, Tab or Ctrl-C is not
// one anyone can work in.
describe('TerminalSession mobile key toolbar', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.stubGlobal('ResizeObserver', MockResizeObserver)
    window.sessionStorage.clear()
    sessionMocks.user = ADMIN
    sessionMocks.pending = false
    vi.stubGlobal('matchMedia', (query: string) => ({
      matches: query === COMPACT_QUERY,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    }))
    lastHandlers = null
    streamMocks.useTerminalStream.mockImplementation((_params: unknown, handlers: TerminalStreamHandlers) => {
      lastHandlers = handlers
      return { sendInput: streamMocks.sendInput, sendResize: streamMocks.sendResize, close: streamMocks.close }
    })
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  async function runningSession() {
    const wrapper = mountSession()
    lastHandlers!.onStarted(attachInfo({ shell: '/bin/sh' }))
    await wrapper.vm.$nextTick()

    return wrapper
  }

  function keyButton(wrapper: Awaited<ReturnType<typeof runningSession>>, label: string) {
    return wrapper.findAll('.term-key').find((button) =>
      button.text() === label || button.attributes('aria-label') === label)!
  }

  it('appears only once a session is running', async () => {
    const wrapper = mountSession()
    expect(wrapper.find('.term-keys').exists()).toBe(false)

    lastHandlers!.onStarted(attachInfo({ shell: '/bin/sh' }))
    await wrapper.vm.$nextTick()

    expect(wrapper.find('.term-keys').exists()).toBe(true)
  })

  it('sends the escape sequence a real key would', async () => {
    const wrapper = await runningSession()

    await keyButton(wrapper, 'Esc').trigger('click')
    expect(streamMocks.sendInput).toHaveBeenCalledWith(new TextEncoder().encode('\u001b'))

    // Focus goes back to the terminal after every toolbar press: a soft keyboard closes the moment
    // its input loses focus, and an operator who tapped Esc wants to keep typing.
    expect(xtermMocks.focus).toHaveBeenCalled()

    await keyButton(wrapper, 'Tab').trigger('click')
    expect(streamMocks.sendInput).toHaveBeenLastCalledWith(new TextEncoder().encode('\t'))

    await keyButton(wrapper, 'Up arrow').trigger('click')
    expect(streamMocks.sendInput).toHaveBeenLastCalledWith(new TextEncoder().encode('\u001b[A'))
  })

  // There is no chord to press on a touch screen: Ctrl arms the next key and disarms itself, and
  // the key it applies to comes from the soft keyboard, which is why it is applied on the way in
  // rather than by the toolbar.
  it('arms Ctrl for the next key typed, then disarms', async () => {
    const wrapper = await runningSession()
    const onDataCb = xtermMocks.onData.mock.calls[0][0] as (data: string) => void

    await keyButton(wrapper, 'Ctrl').trigger('click')
    expect(keyButton(wrapper, 'Ctrl').attributes('aria-pressed')).toBe('true')

    onDataCb('c')
    // 0x03 — the control character for C, which is what Ctrl-C is.
    expect(streamMocks.sendInput).toHaveBeenLastCalledWith(new TextEncoder().encode('\u0003'))

    await wrapper.vm.$nextTick()
    expect(keyButton(wrapper, 'Ctrl').attributes('aria-pressed')).toBe('false')

    onDataCb('c')
    expect(streamMocks.sendInput).toHaveBeenLastCalledWith(new TextEncoder().encode('c'))
  })

  // Ctrl means nothing for an arrow key. Spending the modifier on it would leave the operator
  // typing the next key unmodified without knowing the armed Ctrl had gone.
  it('keeps Ctrl armed for a key it cannot modify', async () => {
    const wrapper = await runningSession()

    await keyButton(wrapper, 'Ctrl').trigger('click')
    await keyButton(wrapper, 'Up arrow').trigger('click')

    expect(streamMocks.sendInput).toHaveBeenLastCalledWith(new TextEncoder().encode('\u001b[A'))
    expect(keyButton(wrapper, 'Ctrl').attributes('aria-pressed')).toBe('true')
  })

  // A character that uppercases to two would otherwise be read as its first letter — 0x13 is XOFF,
  // which freezes the terminal's output and looks like a hang.
  it('sends a character Ctrl cannot modify as typed', async () => {
    const wrapper = await runningSession()
    const onDataCb = xtermMocks.onData.mock.calls[0][0] as (data: string) => void

    await keyButton(wrapper, 'Ctrl').trigger('click')
    onDataCb('ß')

    expect(streamMocks.sendInput).toHaveBeenLastCalledWith(new TextEncoder().encode('ß'))
  })
})
