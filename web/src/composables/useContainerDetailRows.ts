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

import { computed, type Ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Agent } from '@/api/agents'
import type { Container } from '@/api/containers'
import type { Node } from '@/api/nodes'
import type { Task } from '@/api/tasks'
import { ownerLabel, ownerType } from '@/components/detail/ownerType'
import type { useContainerInspectFacts } from '@/composables/useContainerInspectFacts'
import { useRelativeTime } from '@/composables/useTimeFormat'

/** One label/value pair as KV.vue renders it. */
export interface KVRow {
  k: string
  v?: string | null
  mono?: boolean
  /** Filled by the card through KV's named slot: the copyable IDs, the node link, the agent pill. */
  slot?: string
}

/**
 * The container detail grid's label/value sections, as rows.
 *
 * Five of the fourteen sections are nothing but a KV table, so they have no component of their own;
 * building their rows here keeps the grid component a grid rather than half a page of row literals,
 * and keeps each row's source — the projection, the parent service, the task, the inspect document —
 * visible in one place.
 */
export function useContainerDetailRows(input: {
  container: Ref<Container>
  /** Whether the container has a workload page to link to: Swarm, Compose or standalone. */
  hasParentWorkload: Ref<boolean>
  agentStatus: Ref<'online' | 'degraded' | 'offline' | 'unknown'>
  swarmTask: Ref<Task | undefined>
  containerAgent: Ref<Agent | undefined>
  containerNode: Ref<Node | undefined>
  facts: ReturnType<typeof useContainerInspectFacts>
}) {
  const { t } = useI18n()
  const owner = computed(() => ownerType(input.container.value))

  const identityRows = computed((): KVRow[] => [
    { k: t('containers.detail.fields.name'), v: input.container.value.name, mono: true },
    { k: t('containers.detail.fields.shortId'), slot: 'shortId', mono: true },
    { k: t('containers.detail.fields.fullId'), slot: 'fullId', mono: true },
  ])

  // fallow-ignore-next-line complexity
  const ownershipRows = computed((): KVRow[] => {
    const rows: KVRow[] = [{ k: t('containers.detail.fields.owner'), v: ownerLabel(t, owner.value) }]
    const task = input.swarmTask.value
    const cont = input.container.value
    if (input.hasParentWorkload.value) rows.push({ k: t('containers.detail.fields.parentWorkload'), slot: 'parentWorkload' })
    if (owner.value === 'Swarm' && task?.taskId) rows.push({ k: t('containers.detail.fields.taskId'), v: task.taskId, mono: true })
    if (owner.value === 'Swarm' && task?.slot != null) rows.push({ k: t('containers.detail.fields.slot'), v: String(task.slot), mono: true })
    if (owner.value === 'Compose' && cont.composeProject) rows.push({ k: t('containers.detail.fields.composeProject'), v: cont.composeProject, mono: true })
    if (owner.value === 'Compose' && cont.composeService) rows.push({ k: t('containers.detail.fields.composeService'), v: cont.composeService, mono: true })

    return rows
  })

  const lastContact = useRelativeTime(() => input.containerAgent.value?.lastSeenAt)

  const nodeRows = computed((): KVRow[] => [
    input.container.value.nodeId
      ? { k: t('containers.detail.fields.node'), slot: 'node' }
      : { k: t('containers.detail.fields.node'), v: null },
    { k: t('containers.detail.fields.agent'), slot: 'agent' },
    { k: t('containers.detail.fields.lastContact'), v: lastContact.value, mono: true },
    { k: t('containers.detail.fields.engine'), v: input.containerNode.value?.engineVersion ?? input.containerAgent.value?.engineVersion ?? null, mono: true },
  ])

  const processRows = computed((): KVRow[] => [
    { k: t('containers.detail.fields.entrypoint'), v: input.facts.entrypoint.value, mono: true },
    { k: t('containers.detail.fields.command'), v: input.facts.command.value, mono: true },
    { k: t('containers.detail.fields.workdir'), v: input.facts.workdir.value, mono: true },
  ])

  const limitRows = computed((): KVRow[] => [
    { k: t('containers.detail.fields.cpuLimit'), v: input.facts.cpuLimit.value, mono: true },
    { k: t('containers.detail.fields.memLimit'), v: input.facts.memLimit.value, mono: true },
    { k: t('containers.detail.fields.cpuReservation'), v: input.facts.cpuReservation.value, mono: true },
    { k: t('containers.detail.fields.memReservation'), v: input.facts.memReservation.value, mono: true },
  ])

  return { identityRows, ownershipRows, nodeRows, processRows, limitRows }
}
