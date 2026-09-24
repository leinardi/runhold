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

import type { MaybeRefOrGetter } from 'vue'
import type { components } from '@/api/types.gen'

// What the runtime panel can show, and nothing else. Types only: the store, the host that mounts
// the panel and both panel bodies all speak this vocabulary, and keeping it out of any one of them is
// what stops a component and a composable from importing each other.

/** The three views the runtime panel opens on for a workload, container, node or task. */
export type RuntimeTab = 'logs' | 'terminal' | 'inspect'

/** The two views it opens on for a network, volume, config, secret or image. */
export type ResourceTab = 'consumers' | 'inspect'

/** What the runtime panel's Inspect tab can be pointed at. */
export type RuntimeTargetType = 'service' | 'container' | 'node' | 'task'

// Not named ResourceKind: useResourceRemoval already exports one for the four objects it can remove,
// and a second type of that name — differing only by including images — is the kind of ambiguity
// that ends with the wrong one imported.
export type ResourcePanelKind = 'network' | 'volume' | 'config' | 'secret' | 'image'

type ResourceConsumer = components['schemas']['ResourceConsumer']
type SafeToRemove = components['schemas']['SafeToRemove']

/** A resource row as the panel shows it. */
export interface ResourceTarget {
  kind: ResourcePanelKind
  // What the API addresses this object by: a Docker ID, a volume name, or an image reference.
  id: string
  name: string
  // Driver or registry — whatever second fact identifies the object at a glance.
  subline?: string
  // Volumes only, and required for them: a volume name identifies a volume only with its node.
  agentId?: string
  consumers: ResourceConsumer[]
  safeToRemove?: SafeToRemove
  unknownReason?: string | null
}

export interface RuntimePanelRuntimeTarget {
  kind: 'runtime'
  targetType: RuntimeTargetType
  targetId: string
  title: string
  subtitle?: string | null
  tab: RuntimeTab
  // A node's logs are its agent's own: the agent bound to the node, and whether it is reachable.
  // The status is live — an agent can go offline while its logs are open — so it is passed as a
  // getter and read where it is used.
  agentId?: string | null
  agentStatus?: MaybeRefOrGetter<string | null | undefined>
}

export interface RuntimePanelResourceTarget {
  kind: 'resource'
  resourceKind: ResourcePanelKind
  resource: ResourceTarget
  tab: ResourceTab
}

export type RuntimePanelTarget = RuntimePanelRuntimeTarget | RuntimePanelResourceTarget
