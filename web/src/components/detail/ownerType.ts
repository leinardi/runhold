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

import type { Container } from '@/api/containers'
import type { Translate } from '@/lib/translate'

export type OwnerType = 'Swarm' | 'Compose' | 'Standalone'

/**
 * ownerType decides what created a container, which drives the action copy and the recreation
 * expectation an operator is shown.
 *
 * A Compose *service* needs both labels. `com.docker.compose.project` alone says a container was
 * once associated with a project, not that Compose owns it now: anything can set that label, a
 * `docker run --label` included, and Compose's own service actions key off the service name. A
 * container carrying only the project label is therefore standalone — actions apply directly to it,
 * which is the honest expectation, rather than warning that Compose will recreate something it has
 * no service entry for.
 */
export function ownerType(c: Container): OwnerType {
  if (c.serviceId) return 'Swarm'
  if (c.composeProject && c.composeService) return 'Compose'
  return 'Standalone'
}

/** What created a container, as the console names it. */
export function ownerLabel(t: Translate, owner: OwnerType): string {
  switch (owner) {
    case 'Swarm': return t('badges.workloadType.swarm')
    case 'Compose': return t('badges.workloadType.compose')
    case 'Standalone': return t('badges.workloadType.standalone')
  }
}

/** A container named by what created it: one message each, since languages order the two words their own way. */
export function ownedContainerLabel(t: Translate, owner: OwnerType): string {
  switch (owner) {
    case 'Swarm': return t('containers.detail.ownerLabel.swarm')
    case 'Compose': return t('containers.detail.ownerLabel.compose')
    case 'Standalone': return t('containers.detail.ownerLabel.standalone')
  }
}
