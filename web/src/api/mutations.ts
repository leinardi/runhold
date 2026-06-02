import { apiFetch } from './client'
import type { components } from './types.gen'

export type ActionAccepted = components['schemas']['ActionAccepted']

export function restartService(serviceId: string): Promise<ActionAccepted> {
  return apiFetch<ActionAccepted>(`/api/services/${serviceId}/restart`, { method: 'POST' })
}

export function deleteService(serviceId: string): Promise<ActionAccepted> {
  return apiFetch<ActionAccepted>(`/api/services/${serviceId}`, { method: 'DELETE' })
}

export function restartContainer(containerId: string): Promise<ActionAccepted> {
  return apiFetch<ActionAccepted>(`/api/containers/${containerId}/restart`, { method: 'POST' })
}

export function stopContainer(containerId: string): Promise<ActionAccepted> {
  return apiFetch<ActionAccepted>(`/api/containers/${containerId}/stop`, { method: 'POST' })
}

export function deleteContainer(containerId: string): Promise<ActionAccepted> {
  return apiFetch<ActionAccepted>(`/api/containers/${containerId}`, { method: 'DELETE' })
}
