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

export interface LogLine {
  line: string
  ts?: string
  stream?: string
}

export interface LogEndInfo {
  reason?: string
  code?: string
  message?: string
}

type LinesHandler = (lines: LogLine[]) => void
type EndHandler = (info: LogEndInfo) => void

const lineHandlers = new Map<string, Set<LinesHandler>>()
const endHandlers = new Map<string, Set<EndHandler>>()

// A stream's first frames can reach the browser before the page subscribes to it: the start POST
// returns only after the agent was asked, and a fast agent answers first. Frames for a stream with
// no handler are held here and handed over when it subscribes. The buffer is bounded in streams,
// bytes and lines, and each entry expires, because every browser receives every stream's frames
// and most belong to someone else's drawer — those must never accumulate.
const PENDING_MAX_STREAMS = 16
const PENDING_MAX_BYTES = 256 * 1024
const PENDING_MAX_LINES = 2000
const PENDING_TTL_MS = 5000

interface PendingStream {
  firstAt: number
  lines: LogLine[]
  bytes: number
  end?: LogEndInfo
}

// Insertion-ordered, so the first key is always the oldest entry.
const pending = new Map<string, PendingStream>()
let pendingBytes = 0
let pendingLines = 0

function lineBytes(lines: LogLine[]): number {
  return lines.reduce((sum, line) => sum + line.line.length, 0)
}

function dropPending(streamId: string) {
  const entry = pending.get(streamId)
  if (!entry) return
  pendingBytes -= entry.bytes
  pendingLines -= entry.lines.length
  pending.delete(streamId)
}

function expirePending(now: number) {
  for (const [streamId, entry] of pending) {
    if (now - entry.firstAt < PENDING_TTL_MS) break
    dropPending(streamId)
  }
}

function overBudget(): boolean {
  return pending.size > PENDING_MAX_STREAMS || pendingBytes > PENDING_MAX_BYTES || pendingLines > PENDING_MAX_LINES
}

// Oldest streams go first. When only one is left and it is still over budget on its own, its
// oldest lines go: the newest are the ones a late subscriber is about to continue from.
// fallow-ignore-next-line complexity
function evictPending() {
  while (overBudget() && pending.size > 1) {
    const oldest = pending.keys().next().value as string
    dropPending(oldest)
  }
  const [only] = pending.values()
  while (only && (pendingBytes > PENDING_MAX_BYTES || pendingLines > PENDING_MAX_LINES) && only.lines.length > 0) {
    const dropped = only.lines.shift() as LogLine
    only.bytes -= dropped.line.length
    pendingBytes -= dropped.line.length
    pendingLines -= 1
  }
}

function pendingEntry(streamId: string, now: number): PendingStream {
  let entry = pending.get(streamId)
  if (!entry) {
    entry = { firstAt: now, lines: [], bytes: 0 }
    pending.set(streamId, entry)
  }
  return entry
}

function holdChunk(streamId: string, lines: LogLine[]) {
  const now = Date.now()
  expirePending(now)
  const entry = pendingEntry(streamId, now)
  const bytes = lineBytes(lines)
  entry.lines.push(...lines)
  entry.bytes += bytes
  pendingBytes += bytes
  pendingLines += lines.length
  evictPending()
}

function holdEnd(streamId: string, info: LogEndInfo) {
  const now = Date.now()
  expirePending(now)
  pendingEntry(streamId, now).end = info
  evictPending()
}

// Hands a stream's held frames to its handlers, then forgets them. Deferred to a microtask so the
// subscriber has its unsubscribe function before any handler runs, and delivered only if it is
// still subscribed by then.
function flushPending(streamId: string) {
  expirePending(Date.now())
  const entry = pending.get(streamId)
  if (!entry) return
  dropPending(streamId)
  queueMicrotask(() => {
    if (entry.lines.length) {
      for (const handler of lineHandlers.get(streamId) ?? []) handler(entry.lines)
    }
    if (entry.end) {
      for (const handler of endHandlers.get(streamId) ?? []) handler(entry.end)
    }
  })
}

export function subscribeLogStream(streamId: string, onLines: LinesHandler, onEnd: EndHandler): () => void {
  const lines = lineHandlers.get(streamId) ?? new Set<LinesHandler>()
  const ends = endHandlers.get(streamId) ?? new Set<EndHandler>()
  lines.add(onLines)
  ends.add(onEnd)
  lineHandlers.set(streamId, lines)
  endHandlers.set(streamId, ends)
  flushPending(streamId)

  return () => {
    lines.delete(onLines)
    ends.delete(onEnd)
    if (lines.size === 0) lineHandlers.delete(streamId)
    if (ends.size === 0) endHandlers.delete(streamId)
  }
}

export function dispatchLogChunk(streamId: string, lines: LogLine[]) {
  const handlers = lineHandlers.get(streamId)
  if (!handlers?.size) {
    holdChunk(streamId, lines)
    return
  }
  for (const handler of handlers) handler(lines)
}

export function dispatchLogEnd(streamId: string, info: LogEndInfo = {}) {
  const handlers = endHandlers.get(streamId)
  if (!handlers?.size) {
    holdEnd(streamId, info)
    return
  }
  for (const handler of handlers) handler(info)
}
