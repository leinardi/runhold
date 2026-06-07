import { apiFetch } from './client'
export type { LogLine } from './logEvents'

interface LogStreamStarted {
  streamId: string
}

export function startServiceLogs(serviceId: string): Promise<LogStreamStarted> {
  return apiFetch<LogStreamStarted>(`/api/services/${serviceId}/logs`, { method: 'POST' })
}

export function startContainerLogs(containerId: string): Promise<LogStreamStarted> {
  return apiFetch<LogStreamStarted>(`/api/containers/${containerId}/logs`, { method: 'POST' })
}

export function stopLogStream(streamId: string): Promise<void> {
  return apiFetch<void>(`/api/streams/${streamId}`, { method: 'DELETE' })
}
