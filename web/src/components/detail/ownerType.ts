import type { Container } from '@/api/containers'

export type OwnerType = 'Swarm' | 'Compose' | 'Standalone'

export function ownerType(c: Container): OwnerType {
  if (c.serviceId) return 'Swarm'
  if (c.composeProject) return 'Compose'
  return 'Standalone'
}
