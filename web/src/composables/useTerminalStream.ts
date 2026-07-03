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

import { onScopeDispose } from 'vue'
import { useAuthToken } from '@/api/auth'

// Keeps stdin JSON frames well under the 4 MiB wire.MaxMessageBytes limit and avoids a single
// huge synchronous JSON.stringify() call when a user pastes a large block of text.
const STDIN_CHUNK_BYTES = 8192
const PING_INTERVAL_MS = 30_000

export interface TerminalStreamParams {
  containerId: string
  cols: number
  rows: number
  cmd?: string
}

export interface TerminalStreamHandlers {
  onStarted: (shell: string) => void
  onStdout: (data: Uint8Array) => void
  onExit: (code: number | null, reason: string) => void
  onError: (code: string, message: string) => void
  onClose: () => void
}

export interface TerminalStreamHandle {
  sendInput: (data: Uint8Array) => void
  sendResize: (cols: number, rows: number) => void
  close: () => void
}

interface ClientFrame {
  type: 'stdin' | 'resize' | 'ping'
  data?: string
  cols?: number
  rows?: number
}

type ServerFrame =
  | { type: 'started'; sessionId: string; shell: string }
  | { type: 'stdout'; data: string }
  | { type: 'exit'; code: number | null; reason: string }
  | { type: 'error'; code: string; message: string }
  | { type: 'pong' }

function bytesToBase64(bytes: Uint8Array): string {
  let binary = ''
  for (const byte of bytes) binary += String.fromCharCode(byte)
  return btoa(binary)
}

function base64ToBytes(base64: string): Uint8Array {
  const binary = atob(base64)
  const bytes = new Uint8Array(binary.length)
  for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i)
  return bytes
}

function buildWsUrl(params: TerminalStreamParams, token: string | null): string {
  const protocol = window.location.protocol === 'https:' ? 'wss' : 'ws'
  const query = new URLSearchParams({
    containerId: params.containerId,
    cols: String(params.cols),
    rows: String(params.rows),
  })
  if (params.cmd) query.set('cmd', params.cmd)
  if (token) query.set('token', token)
  return `${protocol}://${window.location.host}/api/stream/terminal?${query.toString()}`
}

/**
 * Opens a single terminal WebSocket session. Non-singleton by design (D3): each call creates a
 * fresh connection scoped to its own closures, unlike the shared useEventStream connection —
 * reconnecting after a drop means opening a brand new PTY, never resuming the old one (v0.8).
 */
export function useTerminalStream(params: TerminalStreamParams, handlers: TerminalStreamHandlers): TerminalStreamHandle {
  const { getToken } = useAuthToken()

  const ws = new WebSocket(buildWsUrl(params, getToken()))
  let closed = false
  let pingTimer: ReturnType<typeof setInterval> | null = null

  function send(frame: ClientFrame) {
    if (ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify(frame))
  }

  ws.onopen = () => {
    pingTimer = setInterval(() => send({ type: 'ping' }), PING_INTERVAL_MS)
  }

  ws.onmessage = (event: MessageEvent<string>) => {
    let frame: ServerFrame
    try {
      frame = JSON.parse(event.data) as ServerFrame
    } catch {
      return
    }
    switch (frame.type) {
      case 'started':
        handlers.onStarted(frame.shell)
        break
      case 'stdout':
        handlers.onStdout(base64ToBytes(frame.data))
        break
      case 'exit':
        handlers.onExit(frame.code, frame.reason)
        break
      case 'error':
        handlers.onError(frame.code, frame.message)
        break
      case 'pong':
        break
    }
  }

  ws.onclose = () => {
    if (pingTimer) clearInterval(pingTimer)
    pingTimer = null
    if (!closed) {
      closed = true
      handlers.onClose()
    }
  }

  ws.onerror = () => {
    ws.close()
  }

  function sendInput(data: Uint8Array) {
    for (let offset = 0; offset < data.length; offset += STDIN_CHUNK_BYTES) {
      const chunk = data.subarray(offset, offset + STDIN_CHUNK_BYTES)
      send({ type: 'stdin', data: bytesToBase64(chunk) })
    }
    if (data.length === 0) send({ type: 'stdin', data: '' })
  }

  function sendResize(cols: number, rows: number) {
    send({ type: 'resize', cols, rows })
  }

  function close() {
    closed = true
    if (pingTimer) clearInterval(pingTimer)
    pingTimer = null
    ws.close()
  }

  onScopeDispose(close)

  return { sendInput, sendResize, close }
}
