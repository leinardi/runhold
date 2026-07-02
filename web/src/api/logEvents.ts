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

export function subscribeLogStream(streamId: string, onLines: LinesHandler, onEnd: EndHandler): () => void {
  const lines = lineHandlers.get(streamId) ?? new Set<LinesHandler>()
  const ends = endHandlers.get(streamId) ?? new Set<EndHandler>()
  lines.add(onLines)
  ends.add(onEnd)
  lineHandlers.set(streamId, lines)
  endHandlers.set(streamId, ends)

  return () => {
    lines.delete(onLines)
    ends.delete(onEnd)
    if (lines.size === 0) lineHandlers.delete(streamId)
    if (ends.size === 0) endHandlers.delete(streamId)
  }
}

export function dispatchLogChunk(streamId: string, lines: LogLine[]) {
  for (const handler of lineHandlers.get(streamId) ?? []) handler(lines)
}

export function dispatchLogEnd(streamId: string, info: LogEndInfo = {}) {
  for (const handler of endHandlers.get(streamId) ?? []) handler(info)
}
