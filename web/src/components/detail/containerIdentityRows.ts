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

import type { ComposeIdentity, StandaloneIdentity } from '@/lib/workloadId'

type Translate = (key: string) => string

export interface ContainerIdentityInput {
  identity: ComposeIdentity | StandaloneIdentity
  instanceCount: number
  /** The named instance's container name, for a standalone workload. */
  containerName: string
  group?: string
}

/** Identity & ownership for a Compose or standalone workload (workloads.md § Per-type sections). */
export function containerIdentityRows(input: ContainerIdentityInput, t: Translate): { k: string; v: string }[] {
  const { identity } = input
  const rows = identity.kind === 'compose'
    ? [
        { k: t('workloads.detail.fields.composeProject'), v: identity.project },
        { k: t('workloads.detail.fields.composeService'), v: identity.service },
        { k: t('workloads.detail.fields.instanceCount'), v: String(input.instanceCount) },
        { k: t('workloads.detail.fields.ownership'), v: t('workloads.detail.ownership.compose') },
      ]
    : [
        { k: t('workloads.detail.fields.containerName'), v: input.containerName },
        { k: t('workloads.detail.fields.ownership'), v: t('workloads.detail.ownership.standalone') },
      ]

  // runhold.group, shown here for the same reason a Swarm service shows it: the grouping is part of
  // the declaration, and a workload that declares one should say so wherever it is inspected.
  if (input.group) rows.push({ k: t('workloads.detail.fields.group'), v: input.group })

  return rows
}
