export interface LogLine {
  line: string
  ts?: string
  stream?: string
}

type LinesHandler = (lines: LogLine[]) => void
type EndHandler = () => void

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

export function dispatchLogEnd(streamId: string) {
  for (const handler of endHandlers.get(streamId) ?? []) handler()
}
