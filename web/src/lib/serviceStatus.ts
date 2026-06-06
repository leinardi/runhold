import type { Service } from '@/api/services'

export type ServiceStatus = 'running' | 'pending' | 'failed' | 'paused'

// fallow-ignore-next-line complexity
export function serviceStatus(service: Pick<Service, 'replicasRunning' | 'replicasDesired'>): ServiceStatus {
  const r = service.replicasRunning ?? 0
  const d = service.replicasDesired ?? 0
  if (d === 0) return 'paused'
  if (r === d) return 'running'
  if (r === 0) return 'failed'
  return 'pending'
}
