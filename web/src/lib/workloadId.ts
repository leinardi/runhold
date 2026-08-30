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

// base64url, unpadded — the same encoding Go's base64.RawURLEncoding produces, so an id minted here
// decodes on the server and vice versa.
function base64url(value: string): string {
  const utf8 = new TextEncoder().encode(value)

  let binary = ''
  for (const byte of utf8) binary += String.fromCharCode(byte)

  return btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}
