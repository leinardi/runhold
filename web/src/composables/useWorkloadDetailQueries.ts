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

import { computed, toValue, type MaybeRefOrGetter } from 'vue'
import { useQuery } from '@tanstack/vue-query'
import { getService, serviceKeys } from '@/api/services'
import { listTasks, taskKeys } from '@/api/tasks'
import { getWorkload, workloadKeys } from '@/api/workloads'
import { ApiError } from '@/api/errors'
import { agentKeys, listAgents } from '@/api/agents'
import { listNodes, nodeKeys } from '@/api/nodes'
import { parseWorkloadId } from '@/lib/workloadId'
import { isRolloutMoving, isRolloutPaused } from '@/lib/workloadStatus'
import { type Reachability } from '@/lib/forceRefresh'
import { hostnamesOf } from '@/composables/useNodeNames'
import { isAgentUnreachable } from '@/composables/useAgentReachability'
import { useWorkloadInstances } from '@/composables/useWorkloadInstances'

/**
 * Everything the workload detail page reads before it decides anything: what kind of workload the
 * id names, the two projections that answer for it, and the one question every gated action asks —
 * can this workload's agents be reached.
 *
 * The reachability derivation lives here rather than beside the buttons because it is an answer
 * about the cluster, not about a button: the action bar, the keyboard shortcuts, the deep links and
 * the signal stack must all get the same answer, and the only way to guarantee that is for there to
 * be one.
 *
 * The section components fetch the Swarm reads they render themselves, through the same query keys,
 * so the cache is shared and nothing here has to be handed down a level to be displayed.
 */
export function useWorkloadDetailQueries(workloadId: MaybeRefOrGetter<string>) {
  const id = computed(() => toValue(workloadId))

  // The id says what this workload is before any request is made, which is what decides the
  // endpoints below: a Compose or standalone id resolves on none of the /api/services routes, so
  // asking them is four guaranteed 404s and an empty page.
  const identity = computed(() => parseWorkloadId(id.value))
  const isSwarm = computed(() => identity.value?.kind === 'swarm')
  const containerIdentity = computed(() =>
    identity.value && identity.value.kind !== 'swarm' ? identity.value : null,
  )

  // Swarm keeps its own id: every service endpoint takes it unchanged. The other kinds have none,
  // and an empty string here would make each of those requests an unfiltered one rather than a
  // narrower.
  const serviceId = computed(() => (isSwarm.value ? id.value : ''))

  // The projection: the only source that answers for all three kinds, and what the header, the
  // signals and the per-type sections read. The Swarm-specific queries add what it does not
  // carry — inspect, tasks, rollout forensics, refresh history — and only for a Swarm workload.
  const { data: workload, isPending: workloadPending, isError: workloadErrored, error: workloadError } = useQuery({
    queryKey: computed(() => workloadKeys.detail(id.value)),
    queryFn: ({ signal }) => getWorkload(id.value, signal),
    enabled: computed(() => !!identity.value),
  })

  const { data: service } = useQuery({
    queryKey: computed(() => serviceKeys.detail(serviceId.value)),
    queryFn: ({ signal }) => getService(serviceId.value, signal),
    enabled: isSwarm,
  })

  const { data: tasksData, isError: tasksErrored } = useQuery({
    queryKey: computed(() => taskKeys.list({ serviceId: serviceId.value })),
    queryFn: ({ signal }) => listTasks({ serviceId: serviceId.value, limit: 50 }, signal),
    enabled: isSwarm,
  })

  // Nodes for hostname lookup and for the agent status the gate below reads.
  const { data: nodesData, isError: nodesErrored } = useQuery({
    queryKey: nodeKeys.list(),
    queryFn: ({ signal }) => listNodes({}, signal),
  })

  // Agents for offline detection — data unused here; query kept for background cache warming.
  useQuery({
    queryKey: agentKeys.list(),
    queryFn: ({ signal }) => listAgents(signal),
  })

  // The containers backing a Compose or standalone workload — the same list, through the same query
  // keys, that the container section grid reads.
  const { instances: containerInstances, pending: containerInstancesPending } =
    useWorkloadInstances(containerIdentity)

  // One unambiguous runtime target: a Swarm service id, or the single container that *is* this
  // workload. Two instances have no such target, and picking one silently would attach the operator
  // to a container they did not choose.
  //
  // `workload` is required, not incidental: the container list and the workload projection are
  // separate queries that race, and isBlocked reads its stale flag off the projection
  // (confirmedOffline below). Resolving a target before the projection arrives would report an
  // offline workload as actionable — to the bar, to the L/T/I shortcuts and to a ?runtime= deep
  // link, which is consumed either way.
  const soleInstance = computed(() =>
    containerIdentity.value && workload.value && containerInstances.value.length === 1
      ? containerInstances.value[0]
      : null,
  )

  const tasks = computed(() => tasksData.value?.items ?? [])
  const nodes = computed(() => nodesData.value ?? [])

  // Node IDs of the service's current allocation only (desiredState === 'running'). Retention keeps
  // shutdown/replaced tasks in the same list for 7 days; mirrors the backend's agent-offline flag
  // (groupServiceNodeIDs in internal/api/services/handler.go) so a service rescheduled off a
  // since-recovered-or-removed offline node doesn't keep tripping this off its old task history.
  const reachableTaskNodeIds = computed(() =>
    [...new Set(
      tasks.value.filter(t => t.desiredState === 'running').map(t => t.nodeId).filter(Boolean) as string[],
    )],
  )
  const reachableTaskNodeNames = computed(() => hostnamesOf(nodes.value, reachableTaskNodeIds.value))

  // Backend-confirmed offline, independent of the client-side tasks/nodes queries (it comes
  // straight off the service query) — must take priority over reachabilityUnknown: a query failure
  // elsewhere in this page must never *downgrade* an already-confirmed offline state to merely
  // "unknown".
  const confirmedOffline = computed(() =>
    isSwarm.value
      ? service.value?.flags?.includes('agent-offline') ?? false
      // Container-backed workloads have no tasks/nodes join to do here: the projection already
      // resolved every backing container's agent, and stale is that answer.
      : workload.value?.stale ?? false,
  )

  // A genuine fetch failure (as opposed to still loading) leaves tasks/nodes at their default `[]`
  // fallback, which would otherwise read as "no offline nodes found" — i.e. reachable. Reachability
  // is simply unknown in that case, distinct from the backend confirming a node's agent is actually
  // offline, and the reason strings must not claim "agent offline" for a state that's merely
  // unconfirmed.
  // Only the Swarm shape derives reachability from the tasks/nodes join, so only there can that join
  // fail. For a container-backed workload the projection is the whole answer, and reporting
  // "unknown" because an unrelated query failed would block actions on a workload nothing is wrong
  // with.
  const reachabilityUnknown = computed(
    () => isSwarm.value && (tasksErrored.value || nodesErrored.value),
  )

  // Is any agent running on a currently-desired task node offline? Checked first so the gate fails
  // closed on the backend's authoritative flag (groupServiceNodeIDs in
  // internal/api/services/handler.go) instead of briefly opening up during load or staying open
  // after a failed refetch.
  const isBlocked = computed(() => {
    if (confirmedOffline.value) return true
    if (reachabilityUnknown.value) return true
    const nodeMap = new Map(nodes.value.map(n => [n.nodeId, n]))

    return reachableTaskNodeIds.value.some(nodeId => isAgentUnreachable(nodeMap.get(nodeId)?.agentStatus))
  })

  // The same inputs as isBlocked, normalized into the one reachability state the shared
  // force-refresh helper takes (lib/forceRefresh.ts). confirmedOffline wins over unknown for the
  // reason given on blockedReason; a degraded agent is told apart from an offline one so the
  // helper, not the page, decides how each reads.
  const reachability = computed((): Reachability => {
    if (confirmedOffline.value) return 'offline'
    if (reachabilityUnknown.value) return 'unknown'
    const nodeMap = new Map(nodes.value.map(n => [n.nodeId, n]))
    const statuses = reachableTaskNodeIds.value.map(nodeId => nodeMap.get(nodeId)?.agentStatus)
    if (statuses.includes('offline')) return 'offline'
    if (statuses.some(status => isAgentUnreachable(status))) return 'degraded'

    return 'reachable'
  })

  // Docker's rollout state, which the action gates read (ui/workloads.md: "disabled while an
  // update/rollback is in flight"). Absent when the service has no update history at all.
  const rolloutState = computed(() => service.value?.forensics?.updateState ?? null)
  const inFlight = computed(() => isRolloutMoving(rolloutState.value) || isRolloutPaused(rolloutState.value))

  return {
    identity,
    isSwarm,
    containerIdentity,
    serviceId,
    workload,
    workloadPending,
    workloadErrored,
    // Only a 404 says the workload is gone; any other failure says nothing about whether it exists.
    workloadNotFound: computed(() => workloadError.value instanceof ApiError && workloadError.value.status === 404),
    service,
    tasks,
    containerInstances,
    containerInstancesPending,
    soleInstance,
    reachableTaskNodeNames,
    confirmedOffline,
    reachabilityUnknown,
    isBlocked,
    reachability,
    rolloutState,
    inFlight,
  }
}
