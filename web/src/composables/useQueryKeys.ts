import type { ListServicesParams } from '@/api/services'
import type { ListContainersParams } from '@/api/containers'
import type { ListTasksParams } from '@/api/tasks'
import type { ListAuditParams } from '@/api/audit'
import type { ListNodesParams } from '@/api/nodes'
import type { ListVolumesParams } from '@/api/volumes'

export const queryKeys = {
  services: (params?: ListServicesParams) => ['services', params ?? {}] as const,
  service: (id: string) => ['service', id] as const,
  nodes: (params?: ListNodesParams) => ['nodes', params ?? {}] as const,
  node: (id: string) => ['node', id] as const,
  containers: (params?: ListContainersParams) => ['containers', params ?? {}] as const,
  container: (id: string) => ['container', id] as const,
  tasks: (params?: ListTasksParams) => ['tasks', params ?? {}] as const,
  agents: () => ['agents'] as const,
  networks: () => ['networks'] as const,
  volumes: (params?: ListVolumesParams) => ['volumes', params ?? {}] as const,
  configs: () => ['configs'] as const,
  secrets: () => ['secrets'] as const,
  audit: (params?: ListAuditParams) => ['audit', params ?? {}] as const,
}
