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
import { createListResource } from './listResource'

// The raw Docker document for one object, as the daemon returns it. Read-only: an inspect changes
// nothing, takes no lease and records no audit event.
export type InspectDocument = Record<string, unknown>

export function inspectNetwork(networkId: string, signal?: AbortSignal): Promise<InspectDocument> {
  return apiFetch<InspectDocument>(`/api/networks/${encodeURIComponent(networkId)}/inspect`, { signal })
}

export function inspectConfig(configId: string, signal?: AbortSignal): Promise<InspectDocument> {
  return apiFetch<InspectDocument>(`/api/configs/${encodeURIComponent(configId)}/inspect`, { signal })
}

// Metadata only, and not by omission here: the daemon never returns a secret's value on any read
// path, so what comes back is the name, labels, driver and timestamps.
export function inspectSecret(secretId: string, signal?: AbortSignal): Promise<InspectDocument> {
  return apiFetch<InspectDocument>(`/api/secrets/${encodeURIComponent(secretId)}/inspect`, { signal })
}

export const { keys: configKeys, list: listConfigs } =
  createListResource<components['schemas']['SwarmConfig']>('configs', '/api/configs')

export const { keys: networkKeys, list: listNetworks } =
  createListResource<components['schemas']['Network']>('networks', '/api/networks')

export const { keys: secretKeys, list: listSecrets } =
  createListResource<components['schemas']['SwarmSecret']>('secrets', '/api/secrets')
