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

/**
 * Workload identity, mirroring internal/workloadid on the server.
 *
 * A Swarm service keeps the identity Docker gave it, so every deep link shipped before v0.6 still
 * resolves. A Compose service is (node, project, service) and a standalone container is
 * (node, container); neither tuple survives a URL path segment, and neither can be reconstructed
 * from a display label like "media/web" — which is what the containers page was linking with, so
 * those links went nowhere.
 *
 * The kind is an explicit prefix rather than something inferred from the string's shape: a Docker ID
 * and a base64url payload are both opaque, and guessing wrong points an action at another object.
 */

const COMPOSE_PREFIX = 'cmp_'
const STANDALONE_PREFIX = 'ctr_'

/** The identity layout this module writes. The server refuses any other version. */
const PAYLOAD_VERSION = 1

/** swarmWorkloadId is the service's own Docker ID, unchanged. */
export function swarmWorkloadId(serviceId: string): string {
  return serviceId
}

export function composeWorkloadId(agentId: string, project: string, service: string): string {
  return COMPOSE_PREFIX + base64url(JSON.stringify({
    v: PAYLOAD_VERSION,
    agentId,
    project,
    service,
  }))
}

export function standaloneWorkloadId(agentId: string, containerId: string): string {
  return STANDALONE_PREFIX + base64url(JSON.stringify({
    v: PAYLOAD_VERSION,
    agentId,
    containerId,
  }))
}

/** What kind of workload an id denotes, decided by its prefix and nothing else. */
export type WorkloadKind = 'swarm' | 'compose' | 'standalone'

export interface ComposeIdentity {
  kind: 'compose'
  agentId: string
  project: string
  service: string
}

export interface StandaloneIdentity {
  kind: 'standalone'
  agentId: string
  containerId: string
}

export interface SwarmIdentity {
  kind: 'swarm'
  serviceId: string
}

export type WorkloadIdentity = SwarmIdentity | ComposeIdentity | StandaloneIdentity

export function workloadKind(id: string): WorkloadKind {
  if (id.startsWith(COMPOSE_PREFIX)) return 'compose'
  if (id.startsWith(STANDALONE_PREFIX)) return 'standalone'

  return 'swarm'
}

/**
 * parseWorkloadId decodes what an id says about itself, so a page can fetch a workload's instances
 * without waiting for a round trip to tell it which endpoint to use.
 *
 * Returns null for a malformed payload — a wrong version, bad base64, or missing fields. Not a
 * throw and not a partial object: an id the server would reject must not become a request against
 * whatever fields did decode.
 */
export function parseWorkloadId(id: string): WorkloadIdentity | null {
  const kind = workloadKind(id)

  if (kind === 'swarm') return id ? { kind, serviceId: id } : null

  const payload = decodePayload(id.slice(4))
  if (!payload || payload['v'] !== PAYLOAD_VERSION) return null

  const agentId = stringField(payload, 'agentId')
  if (!agentId) return null

  if (kind === 'compose') {
    const project = stringField(payload, 'project')
    const service = stringField(payload, 'service')
    if (!project || !service) return null

    return { kind, agentId, project, service }
  }

  const containerId = stringField(payload, 'containerId')
  if (!containerId) return null

  return { kind, agentId, containerId }
}

function stringField(payload: Record<string, unknown>, key: string): string {
  const value = payload[key]

  return typeof value === 'string' ? value : ''
}

function decodePayload(encoded: string): Record<string, unknown> | null {
  try {
    const padded = encoded.replace(/-/g, '+').replace(/_/g, '/')
    const bytes = Uint8Array.from(atob(padded), (c) => c.charCodeAt(0))
    const parsed: unknown = JSON.parse(new TextDecoder().decode(bytes))

    return parsed && typeof parsed === 'object' ? (parsed as Record<string, unknown>) : null
  } catch {
    return null
  }
}

// base64url, unpadded — the same encoding Go's base64.RawURLEncoding produces, so an id minted here
// decodes on the server and vice versa.
function base64url(value: string): string {
  const utf8 = new TextEncoder().encode(value)

  let binary = ''
  for (const byte of utf8) binary += String.fromCharCode(byte)

  return btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}
