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

/* eslint-disable vue/one-component-per-file */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent } from 'vue'
import { mount } from '@vue/test-utils'
import type { TerminalAttachInfo, TerminalStreamHandle, TerminalStreamHandlers } from './useTerminalStream'

// Each ticket request answers with a new ticket, so a test can tell which connection used which.
const mockTickets = vi.hoisted(() => ({ issued: 0, fail: false }))
const mockCreateStreamTicket = vi.hoisted(() =>
  vi.fn(() => {
    if (mockTickets.fail) return Promise.reject(new Error('ticket refused'))
    mockTickets.issued++
    return Promise.resolve({ ticket: `tk-${mockTickets.issued}`, route: 'terminal', expiresAt: '' })
  }),
)

vi.mock('@/api/streamTickets', async (importOriginal) => ({
  ...await importOriginal<typeof import('@/api/streamTickets')>(),
  createStreamTicket: mockCreateStreamTicket,
}))

// The socket opens once the ticket request has resolved.
async function flush() {
  await vi.advanceTimersByTimeAsync(0)
}

type WsHandler<E = Event> = ((e: E) => void) | null

interface MockWs {
  url: string
  readyState: number
  send: (data: string) => void
  close: () => void
  onopen: WsHandler
  onclose: WsHandler<CloseEvent>
  onerror: WsHandler
  onmessage: WsHandler<MessageEvent>
}

let lastWs: MockWs | null = null

class MockWebSocket {
  static CONNECTING = 0
  static OPEN = 1
  static CLOSING = 2
  static CLOSED = 3
  readyState = MockWebSocket.OPEN
  onopen: WsHandler = null
  onclose: WsHandler<CloseEvent> = null
  onerror: WsHandler = null
  onmessage: WsHandler<MessageEvent> = null
  send = vi.fn()
  close = vi.fn(() => {
    this.readyState = MockWebSocket.CLOSED
    this.onclose?.(new CloseEvent('close'))
  })

  constructor(public url: string) {
    lastWs = this as unknown as MockWs
  }
}

function fireMessage(data: unknown) {
  lastWs!.onmessage!(new MessageEvent('message', { data: JSON.stringify(data) }))
}

function sentFrames(): Record<string, unknown>[] {
  return (lastWs!.send as ReturnType<typeof vi.fn>).mock.calls.map(
    (call: unknown[]) => JSON.parse(call[0] as string) as Record<string, unknown>,
  )
}

describe('useTerminalStream', () => {
  let handle: TerminalStreamHandle
  let handlers: TerminalStreamHandlers

  beforeEach(async () => {
    vi.useFakeTimers()
    vi.clearAllMocks()
    lastWs = null
    mockTickets.issued = 0
    mockTickets.fail = false
    vi.stubGlobal('WebSocket', MockWebSocket)

    handlers = {
      onStarted: vi.fn<(info: TerminalAttachInfo) => void>(),
      onAttached: vi.fn<(info: TerminalAttachInfo) => void>(),
      onStdout: vi.fn<(data: Uint8Array) => void>(),
      onExit: vi.fn<(code: number | null, reason: string) => void>(),
      onError: vi.fn<(code: string, message: string) => void>(),
      onClose: vi.fn<() => void>(),
    }

    const { useTerminalStream } = await import('./useTerminalStream')
    mount(
      defineComponent({
        setup() {
          handle = useTerminalStream({ containerId: 'ctr-1', cols: 80, rows: 24 }, handlers)
        },
        template: '<div/>',
      }),
      { attachTo: document.body },
    )
    await flush()
  })

  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it('opens a WebSocket to /api/stream/terminal with containerId/cols/rows', () => {
    expect(lastWs).not.toBeNull()
    expect(lastWs!.url).toContain('/api/stream/terminal')
    expect(lastWs!.url).toContain('containerId=ctr-1')
    expect(lastWs!.url).toContain('cols=80')
    expect(lastWs!.url).toContain('rows=24')
    expect(lastWs!.url).toContain('ticket=tk-1')
    expect(lastWs!.url).not.toContain('token=')
    expect(mockCreateStreamTicket).toHaveBeenCalledWith({ route: 'terminal', containerId: 'ctr-1' })
  })

  it('includes cmd when provided, and never a long-lived token', async () => {
    const { useTerminalStream } = await import('./useTerminalStream')
    mount(defineComponent({
      setup() { useTerminalStream({ containerId: 'ctr-2', cols: 80, rows: 24, cmd: '/busybox/sh' }, handlers) },
      template: '<div/>',
    }))
    await flush()
    expect(lastWs!.url).toContain('cmd=%2Fbusybox%2Fsh')
    expect(lastWs!.url).not.toContain('token=')
  })

  // A ticket works once, so a reconnect — which is a new call — must never reuse the last one.
  it('fetches a fresh ticket for every connection, including a reconnect', async () => {
    const first = lastWs!
    first.close()

    const { useTerminalStream } = await import('./useTerminalStream')
    mount(defineComponent({
      setup() { useTerminalStream({ sessionId: 'sess-1', previousAttachmentId: 'att-1', cols: 80, rows: 24 }, handlers) },
      template: '<div/>',
    }))
    await flush()

    expect(mockCreateStreamTicket).toHaveBeenCalledTimes(2)
    expect(mockCreateStreamTicket).toHaveBeenLastCalledWith({ route: 'terminal', sessionId: 'sess-1' })
    expect(first.url).toContain('ticket=tk-1')
    expect(lastWs!.url).toContain('ticket=tk-2')
  })

  it('a failed ticket request closes without opening a socket', async () => {
    mockTickets.fail = true
    lastWs = null
    const onClose = vi.fn<() => void>()

    const { useTerminalStream } = await import('./useTerminalStream')
    mount(defineComponent({
      setup() { useTerminalStream({ containerId: 'ctr-3', cols: 80, rows: 24 }, { ...handlers, onClose }) },
      template: '<div/>',
    }))
    await flush()

    expect(lastWs).toBeNull()
    expect(onClose).toHaveBeenCalledTimes(1)
  })

  it('close() before the ticket arrives opens nothing', async () => {
    lastWs = null

    const { useTerminalStream } = await import('./useTerminalStream')
    let early: TerminalStreamHandle | undefined
    mount(defineComponent({
      setup() { early = useTerminalStream({ containerId: 'ctr-4', cols: 80, rows: 24 }, handlers) },
      template: '<div/>',
    }))
    early!.close()
    await flush()

    expect(lastWs).toBeNull()
  })

  // Attach mode is a different request from a start. Sending containerId alongside sessionId would
  // let the server pick one while the caller believed it had asked for the other.
  it('builds an attach URL and omits the start-only params', async () => {
    const { useTerminalStream } = await import('./useTerminalStream')
    mount(defineComponent({
      setup() {
        useTerminalStream(
          {
            sessionId: 'sess-9',
            previousAttachmentId: 'att-8',
            containerId: 'ctr-ignored',
            cmd: '/bin/sh',
            cols: 100,
            rows: 40,
          },
          handlers,
        )
      },
      template: '<div/>',
    }))
    await flush()

    expect(mockCreateStreamTicket).toHaveBeenLastCalledWith({ route: 'terminal', sessionId: 'sess-9' })
    expect(lastWs!.url).toContain('sessionId=sess-9')
    expect(lastWs!.url).toContain('previousAttachmentId=att-8')
    expect(lastWs!.url).toContain('cols=100')
    expect(lastWs!.url).not.toContain('containerId')
    expect(lastWs!.url).not.toContain('cmd=')
    expect(lastWs!.url).not.toContain('takeover')
  })

  it('sends takeover only when it is asked for', async () => {
    const { useTerminalStream } = await import('./useTerminalStream')
    mount(defineComponent({
      setup() {
        useTerminalStream({ sessionId: 'sess-9', takeover: true, cols: 80, rows: 24 }, handlers)
      },
      template: '<div/>',
    }))
    await flush()

    expect(lastWs!.url).toContain('takeover=true')
    expect(lastWs!.url).not.toContain('previousAttachmentId')
  })

  it('dispatches started/stdout/exit/error frames to handlers', () => {
    fireMessage({
      type: 'started',
      sessionId: 'sess-1',
      attachmentId: 'att-1',
      shell: '/bin/sh',
      idleTimeoutMs: 1_800_000,
    })
    expect(handlers.onStarted).toHaveBeenCalledWith({
      sessionId: 'sess-1',
      attachmentId: 'att-1',
      shell: '/bin/sh',
      idleTimeoutMs: 1_800_000,
    })

    const payload = new TextEncoder().encode('hello')
    const b64 = btoa(String.fromCharCode(...payload))
    fireMessage({ type: 'stdout', data: b64 })
    expect(handlers.onStdout).toHaveBeenCalledTimes(1)
    const received = (handlers.onStdout as unknown as ReturnType<typeof vi.fn>).mock.calls[0][0] as Uint8Array
    expect(Array.from(received)).toEqual(Array.from(payload))

    fireMessage({ type: 'exit', code: 0, reason: 'eof' })
    expect(handlers.onExit).toHaveBeenCalledWith(0, 'eof')

    const tried = [{ path: '/bin/bash', found: false }]
    fireMessage({ type: 'error', code: 'shell_not_found', message: 'tried /bin/bash: no shell found', tried })
    expect(handlers.onError).toHaveBeenCalledWith('shell_not_found', 'tried /bin/bash: no shell found', tried)
  })

  // How the shell was chosen rides on both frames, so a resumed session can say it too.
  it('passes the probe trace and the custom marker through started and attached', () => {
    const tried = [
      { path: '/bin/bash', found: false },
      { path: '/bin/sh', found: true },
    ]
    fireMessage({ type: 'started', sessionId: 's', attachmentId: 'a', shell: '/bin/sh', tried, custom: false, idleTimeoutMs: 0 })
    expect(handlers.onStarted).toHaveBeenCalledWith(expect.objectContaining({ tried, custom: false }))

    fireMessage({
      type: 'attached',
      sessionId: 's',
      attachmentId: 'b',
      shell: '/bin/ash',
      custom: true,
      idleTimeoutMs: 0,
      replayTruncated: false,
    })
    expect(handlers.onAttached).toHaveBeenCalledWith(expect.objectContaining({ shell: '/bin/ash', custom: true, tried: undefined }))
  })

  // An attach is a distinct frame from a start: it carries the replay marker, and the caller has
  // to know which of the two it got in order to decide what to show.
  it('dispatches an attached frame with its replay marker', () => {
    fireMessage({
      type: 'attached',
      sessionId: 'sess-1',
      attachmentId: 'att-2',
      shell: '/bin/sh',
      idleTimeoutMs: 0,
      replayTruncated: true,
    })

    expect(handlers.onAttached).toHaveBeenCalledWith({
      sessionId: 'sess-1',
      attachmentId: 'att-2',
      shell: '/bin/sh',
      idleTimeoutMs: 0,
      replayTruncated: true,
    })
    expect(handlers.onStarted).not.toHaveBeenCalled()
  })

  it('ignores malformed JSON messages', () => {
    expect(() => {
      lastWs!.onmessage!(new MessageEvent('message', { data: '{not-json}' }))
    }).not.toThrow()
    expect(handlers.onStarted).not.toHaveBeenCalled()
  })

  it('sends stdin as a base64 frame', () => {
    handle.sendInput(new TextEncoder().encode('ls\n'))
    const frames = sentFrames()
    expect(frames).toContainEqual({ type: 'stdin', data: btoa('ls\n') })
  })

  it('splits large stdin payloads into multiple chunked frames', () => {
    const big = new Uint8Array(20_000).fill(65) // 'A' * 20000, well above the 8KiB chunk size
    handle.sendInput(big)
    const stdinFrames = sentFrames().filter((f) => f.type === 'stdin')
    expect(stdinFrames.length).toBeGreaterThan(1)
    const totalBytes = stdinFrames.reduce((sum, f) => sum + atob(f.data as string).length, 0)
    expect(totalBytes).toBe(big.length)
  })

  it('sends a resize frame', () => {
    handle.sendResize(120, 40)
    expect(sentFrames()).toContainEqual({ type: 'resize', cols: 120, rows: 40 })
  })

  it('sends a ping frame every 30s while connected', () => {
    lastWs!.onopen!(new Event('open'))
    vi.advanceTimersByTime(30_000)
    expect(sentFrames()).toContainEqual({ type: 'ping' })
  })

  it('calls onClose exactly once when the server closes the connection', () => {
    lastWs!.onclose!(new CloseEvent('close'))
    lastWs!.onclose!(new CloseEvent('close'))
    expect(handlers.onClose).toHaveBeenCalledTimes(1)
  })

  it('close() closes the socket without invoking onClose again', () => {
    handle.close()
    expect(lastWs!.close).toHaveBeenCalled()
    expect(handlers.onClose).not.toHaveBeenCalled()
  })

  it('onerror closes the underlying socket', () => {
    lastWs!.onerror!(new Event('error'))
    expect(lastWs!.close).toHaveBeenCalled()
  })
})
