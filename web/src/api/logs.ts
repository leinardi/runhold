export interface LogLine {
  line: string
  ts?: string
  stream?: string
}

type LinesHandler = (lines: LogLine[]) => void
type EndHandler = () => void

const lineHandlers = new Map<string, LinesHandler>()
const endHandlers = new Map<string, EndHandler>()

export function dispatchLogChunk(streamId: string, lines: LogLine[]) {
  lineHandlers.get(streamId)?.(lines)
}

export function dispatchLogEnd(streamId: string) {
  endHandlers.get(streamId)?.()
}
