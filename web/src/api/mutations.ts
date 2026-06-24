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
