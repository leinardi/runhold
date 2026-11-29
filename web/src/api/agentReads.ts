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

// Query keys for reads that cost an agent round trip: every inspect and every on-demand stats
// sample dispatches to a node and waits for its answer.
//
// They live under their own root, never under a list root such as serviceKeys.all. TanStack
// matches invalidations by prefix, so a key nested under serviceKeys.all is refetched by every
// invalidation of that root — and inventory.updated invalidates it on every inventory change,
// which during a rollout is many times a second. That drags a node round trip along with every
// controller read.
//
// The rule for what may invalidate these: an inspect document changes when the spec changes, not
// when a task moves. Only a spec change (a digest refresh) invalidates an inspect; container
// inspects get no event invalidation at all; stats never refetch on an event — they poll, and that
// is their contract. Removing an object evicts its inspect with removeQueries.
//
// Keys only: the fetchers stay in their resource modules.
export const agentReadKeys = {
  all: ['agent-read'] as const,
  inspectService: (id: string) => [...agentReadKeys.all, 'inspect', 'service', id] as const,
  inspectContainer: (id: string) => [...agentReadKeys.all, 'inspect', 'container', id] as const,
  // A node inspect is the engine's own `docker info`, taken by the agent bound to that node.
  inspectNode: (id: string) => [...agentReadKeys.all, 'inspect', 'node', id] as const,
  inspectNetwork: (id: string) => [...agentReadKeys.all, 'inspect', 'network', id] as const,
  inspectConfig: (id: string) => [...agentReadKeys.all, 'inspect', 'config', id] as const,
  inspectSecret: (id: string) => [...agentReadKeys.all, 'inspect', 'secret', id] as const,
  // A volume name identifies a volume only together with its node, so the agent is part of the
  // key: the same name on two nodes is two different documents.
  inspectVolume: (agentId: string, name: string) =>
    [...agentReadKeys.all, 'inspect', 'volume', agentId, name] as const,
  statsService: (id: string) => [...agentReadKeys.all, 'stats', 'service', id] as const,
  statsContainer: (id: string) => [...agentReadKeys.all, 'stats', 'container', id] as const,
  // A container's last healthcheck probes, read from its inspect document when the section opens.
  healthContainer: (id: string) => [...agentReadKeys.all, 'health', 'container', id] as const,
}
