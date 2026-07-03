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
import type { TerminalStreamHandle, TerminalStreamHandlers } from './useTerminalStream'

const mockAuth = vi.hoisted(() => ({ token: null as string | null }))

vi.mock('@/api/auth', () => ({
  useAuthToken: () => ({ getToken: () => mockAuth.token }),
}))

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
    mockAuth.token = null
    vi.stubGlobal('WebSocket', MockWebSocket)

    handlers = {
      onStarted: vi.fn<(shell: string) => void>(),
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
    expect(lastWs!.url).not.toContain('token=')
  })

  it('includes the auth token and cmd when provided', async () => {
    mockAuth.token = 'tok-1'
    const { useTerminalStream } = await import('./useTerminalStream')
    mount(defineComponent({
      setup() { useTerminalStream({ containerId: 'ctr-2', cols: 80, rows: 24, cmd: '/busybox/sh' }, handlers) },
      template: '<div/>',
    }))
    expect(lastWs!.url).toContain('token=tok-1')
    expect(lastWs!.url).toContain('cmd=%2Fbusybox%2Fsh')
  })

  it('dispatches started/stdout/exit/error frames to handlers', () => {
    fireMessage({ type: 'started', sessionId: 'sess-1', shell: '/bin/sh' })
    expect(handlers.onStarted).toHaveBeenCalledWith('/bin/sh')

    const payload = new TextEncoder().encode('hello')
    const b64 = btoa(String.fromCharCode(...payload))
    fireMessage({ type: 'stdout', data: b64 })
    expect(handlers.onStdout).toHaveBeenCalledTimes(1)
    const received = (handlers.onStdout as unknown as ReturnType<typeof vi.fn>).mock.calls[0][0] as Uint8Array
    expect(Array.from(received)).toEqual(Array.from(payload))

    fireMessage({ type: 'exit', code: 0, reason: 'eof' })
    expect(handlers.onExit).toHaveBeenCalledWith(0, 'eof')

    fireMessage({ type: 'error', code: 'shell_not_found', message: 'tried /bin/bash: no shell found' })
    expect(handlers.onError).toHaveBeenCalledWith('shell_not_found', 'tried /bin/bash: no shell found')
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
