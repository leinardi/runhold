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
import { createStreamTicket, streamUrl, type StreamTicketRequest } from '@/api/streamTickets'

// Keeps stdin JSON frames well under the 4 MiB wire.MaxMessageBytes limit and avoids a single
// huge synchronous JSON.stringify() call when a user pastes a large block of text.
const STDIN_CHUNK_BYTES = 8192
const PING_INTERVAL_MS = 30_000

/**
 * Either a start (containerId) or an attach (sessionId). A session outlives the socket that opened
 * it, so reconnecting means attaching to the one already running rather than starting another.
 */
export interface TerminalStreamParams {
  containerId?: string
  cmd?: string
  /** Attach mode: the session to re-attach to. */
  sessionId?: string
  /**
   * The attachment this client believes it holds. When it names the live one the server admits
   * the reconnect without a takeover; when it names one that was aborted, the server answers with
   * the reason it was aborted instead.
   */
  previousAttachmentId?: string
  /** Claim a live attachment held by another connection of the same owner. */
  takeover?: boolean
  cols: number
  rows: number
}

/** One candidate the agent probed while negotiating a shell, in probe order. */
export interface TerminalShellProbe {
  path: string
  found: boolean
}

/** What the server tells a client about the session it just started or attached to. */
export interface TerminalAttachInfo {
  sessionId: string
  attachmentId: string
  shell: string
  /**
   * The agent's probe trace: every failed candidate, then the winner. Absent for a custom command,
   * which is not probed, and from an agent too old to report it.
   */
  tried?: TerminalShellProbe[]
  /** The session was started with a custom command rather than the probed shells. */
  custom?: boolean
  /** 0 when no idle timeout is configured. */
  idleTimeoutMs: number
  /** Attach only: output older than the replay buffer was discarded. */
  replayTruncated?: boolean
}

export interface TerminalStreamHandlers {
  onStarted: (info: TerminalAttachInfo) => void
  onAttached: (info: TerminalAttachInfo) => void
  onStdout: (data: Uint8Array) => void
  onExit: (code: number | null, reason: string) => void
  /** tried is set only for shell_not_found: every candidate the agent probed. */
  onError: (code: string, message: string, tried?: TerminalShellProbe[]) => void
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
  | {
      type: 'started'
      sessionId: string
      attachmentId: string
      shell: string
      tried?: TerminalShellProbe[]
      custom?: boolean
      idleTimeoutMs: number
    }
  | {
      type: 'attached'
      sessionId: string
      attachmentId: string
      shell: string
      tried?: TerminalShellProbe[]
      custom?: boolean
      idleTimeoutMs: number
      replayTruncated: boolean
    }
  | { type: 'stdout'; data: string }
  | { type: 'exit'; code: number | null; reason: string }
  | { type: 'error'; code: string; message: string; tried?: TerminalShellProbe[] }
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

function buildQuery(params: TerminalStreamParams): URLSearchParams {
  const query = new URLSearchParams({
    cols: String(params.cols),
    rows: String(params.rows),
  })

  // sessionId wins: an attach is a different request from a start, and sending both would let the
  // server pick one while the caller believed it had asked for the other.
  if (params.sessionId) {
    query.set('sessionId', params.sessionId)
    if (params.previousAttachmentId) query.set('previousAttachmentId', params.previousAttachmentId)
    if (params.takeover) query.set('takeover', 'true')
  } else {
    if (params.containerId) query.set('containerId', params.containerId)
    if (params.cmd) query.set('cmd', params.cmd)
  }

  return query
}

// The ticket is bound to the same target the query names, with the same precedence.
function ticketRequest(params: TerminalStreamParams): StreamTicketRequest {
  return params.sessionId
    ? { route: 'terminal', sessionId: params.sessionId }
    : { route: 'terminal', containerId: params.containerId }
}

/**
 * Opens a single terminal WebSocket connection. Non-singleton by design: each call creates a fresh
 * connection scoped to its own closures, unlike the shared useEventStream connection.
 *
 * Closing this socket detaches; it does not end the session. Reconnecting attaches to the PTY that
 * kept running, replaying its recent output — the caller decides whether to attach or to start
 * something new.
 *
 * Every call first fetches its own single-use ticket for exactly this target, then opens the
 * socket with it; a reconnect is a new call and so a new ticket. Input sent before the socket is
 * open is dropped, as it would be on a socket still connecting. A failed ticket request ends in
 * onClose exactly like a socket that could not connect, so the caller's reconnect and sign-in
 * handling applies to it unchanged.
 */
export function useTerminalStream(params: TerminalStreamParams, handlers: TerminalStreamHandlers): TerminalStreamHandle {
  let ws: WebSocket | null = null
  let closed = false
  let pingTimer: ReturnType<typeof setInterval> | null = null

  function send(frame: ClientFrame) {
    if (ws?.readyState === WebSocket.OPEN) ws.send(JSON.stringify(frame))
  }

  function finish() {
    if (pingTimer) clearInterval(pingTimer)
    pingTimer = null
    if (!closed) {
      closed = true
      handlers.onClose()
    }
  }

  function open(socket: WebSocket) {
    ws = socket

    socket.onopen = () => {
      pingTimer = setInterval(() => send({ type: 'ping' }), PING_INTERVAL_MS)
    }

    socket.onmessage = (event: MessageEvent<string>) => {
      let frame: ServerFrame
      try {
        frame = JSON.parse(event.data) as ServerFrame
      } catch {
        return
      }
      switch (frame.type) {
        case 'started':
          handlers.onStarted({
            sessionId: frame.sessionId,
            attachmentId: frame.attachmentId,
            shell: frame.shell,
            tried: frame.tried,
            custom: frame.custom,
            idleTimeoutMs: frame.idleTimeoutMs,
          })
          break
        case 'attached':
          handlers.onAttached({
            sessionId: frame.sessionId,
            attachmentId: frame.attachmentId,
            shell: frame.shell,
            tried: frame.tried,
            custom: frame.custom,
            idleTimeoutMs: frame.idleTimeoutMs,
            replayTruncated: frame.replayTruncated,
          })
          break
        case 'stdout':
          handlers.onStdout(base64ToBytes(frame.data))
          break
        case 'exit':
          handlers.onExit(frame.code, frame.reason)
          break
        case 'error':
          handlers.onError(frame.code, frame.message, frame.tried)
          break
        case 'pong':
          break
      }
    }

    socket.onclose = finish

    socket.onerror = () => {
      socket.close()
    }
  }

  createStreamTicket(ticketRequest(params)).then(
    ({ ticket }) => {
      if (closed) return
      open(new WebSocket(streamUrl('/api/stream/terminal', ticket, buildQuery(params))))
    },
    () => {
      if (!closed) finish()
    },
  )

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
    ws?.close()
  }

  onScopeDispose(close)

  return { sendInput, sendResize, close }
}
