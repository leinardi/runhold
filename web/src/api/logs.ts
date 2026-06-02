import { apiFetch } from './client'

export interface LogLine {
  line: string
  ts?: string
  stream?: string
}

// HTTP: start / stop

export function startContainerLogStream(containerId: string): Promise<{ streamId: string }> {
  return apiFetch<{ streamId: string }>(`/api/containers/${containerId}/logs`, { method: 'POST' })
}

export function stopLogStream(streamId: string): Promise<void> {
  return apiFetch<void>(`/api/streams/${streamId}`, { method: 'DELETE' })
}

// Subscriber registry — populated by LogsDrawer; dispatched by useEventStream

type LinesHandler = (lines: LogLine[]) => void
type EndHandler = () => void

const lineHandlers = new Map<string, LinesHandler>()
const endHandlers = new Map<string, EndHandler>()

export function subscribeLogStream(
  streamId: string,
  onLines: LinesHandler,
  onEnd: EndHandler,
): () => void {
  lineHandlers.set(streamId, onLines)
  endHandlers.set(streamId, onEnd)
  return () => {
    lineHandlers.delete(streamId)
    endHandlers.delete(streamId)
  }
}

export function dispatchLogChunk(streamId: string, lines: LogLine[]) {
  lineHandlers.get(streamId)?.(lines)
}

export function dispatchLogEnd(streamId: string) {
  endHandlers.get(streamId)?.()
}
