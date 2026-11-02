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

// The Containers page's search (containers.md): what an operator can see on a card is what they can
// type. That is the node's name rather than its ID, and the workload a container belongs to whatever
// its kind, plus the container ID by prefix, the way Docker accepts one.

interface ContainerSearchFields {
  containerId: string
  name: string
  imageRef: string
  /** The node's name as the card shows it, or its ID while the name is unknown. */
  nodeName: string | null
  /** The owning workload's name: the Swarm service, the Compose service or the standalone name. */
  workloadName: string | null
  composeProject?: string | null
}

export function matchesContainerSearch(query: string, fields: ContainerSearchFields): boolean {
  const q = query.trim().toLowerCase()
  if (!q) return true

  if (fields.containerId.toLowerCase().startsWith(q)) return true

  return [fields.name, fields.imageRef, fields.nodeName, fields.workloadName, fields.composeProject]
    .some((value) => !!value && value.toLowerCase().includes(q))
}
