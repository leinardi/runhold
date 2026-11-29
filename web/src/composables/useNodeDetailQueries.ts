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
import { useI18n } from 'vue-i18n'
import { useQuery } from '@tanstack/vue-query'
import { getNode, nodeKeys } from '@/api/nodes'
import { agentKeys, listAgents } from '@/api/agents'
import { agentServesOwnLogs, isAgentUnreachable } from '@/composables/useAgentReachability'
import { useNodeDiskPressure } from '@/composables/useProblems'
import { isNotFoundError } from '@/api/errors'

const PERCENT = 100

// The agent's heartbeat cadence: the list behind the heartbeat age is re-read as often as a new
// heartbeat can land. No stream event announces a heartbeat (only an agent's status change
// invalidates the agent list), so without this the age would count up from the page's first read.
const AGENT_HEARTBEAT_MS = 30_000

/**
 * What this node *is*: the projection, the reachability every gated action reads, and the host
 * readings the summary tiles show.
 *
 * The sections below the tiles fetch what they render themselves, so this deliberately stops at the
 * node itself — the workloads table's tasks and services, and the event timeline's audit page, are
 * that section's reads and live with it.
 */
export function useNodeDetailQueries(nodeId: MaybeRefOrGetter<string>) {
  const { t } = useI18n()
  const id = computed(() => toValue(nodeId))

  const { data: node, isPending, isError: nodeErrored, error: nodeError } = useQuery({
    queryKey: computed(() => nodeKeys.detail(id.value)),
    queryFn: ({ signal }) => getNode(id.value, signal),
  })

  // The heartbeat is the agent's: it lands every 30 s, where the node's own lastSeenAt moves only on
  // the 5-minute resync (QA-163). The node's stands in until the agent list answers, or when no
  // agent is bound.
  const { data: agents } = useQuery({
    queryKey: agentKeys.list(),
    queryFn: ({ signal }) => listAgents(signal),
    refetchInterval: AGENT_HEARTBEAT_MS,
  })
  const heartbeatAt = computed(() => {
    const agentId = node.value?.agentId
    const agent = agentId ? agents.value?.find((candidate) => candidate.agentId === agentId) : undefined
    return agent?.lastSeenAt ?? node.value?.lastSeenAt ?? null
  })

  const isOffline = computed(() => isAgentUnreachable(node.value?.agentStatus))
  const isLeader = computed(() => node.value?.managerStatus === 'leader')

  // Unavailable only when no agent session can answer: none bound, or the bound one not online or
  // degraded. The drawer answers with the same predicate, so the two never disagree.
  const agentLogsUnavailable = computed(() =>
    !node.value?.agentId || !agentServesOwnLogs(node.value.agentStatus),
  )
  const agentLogsReason = computed(() => (
    node.value?.agentId ? t('nodes.detail.action.agentLogsOffline') : t('nodes.detail.action.agentLogsNoAgent')
  ))

  // Disk pressure is the same verdict the dashboard's Problems list reports for this node, read from
  // the same projection rather than recomputed from a percentage: the thresholds are controller
  // config, and two places comparing them independently is how the two surfaces come to disagree.
  // It reads as a header badge as well as the reclaimable tile's colour, because the tile is a
  // number and the badge is the verdict (ui/nodes.md).
  const { severityFor } = useNodeDiskPressure()

  // Telemetry is gated on the agent's session, not on whether actions are available. The rest of
  // this page keys off isAgentUnreachable, which also covers `degraded` — an agent whose socket is
  // up but whose Docker daemon is not — and that is right for actions and wrong here: a degraded
  // agent still takes and reports host readings, and hiding them would leave this page saying
  // "unknown" about a node the dashboard is at that moment reporting disk pressure for.
  const readingStale = computed(() => node.value?.agentStatus === 'offline')
  const pressure = computed(() => (readingStale.value ? undefined : severityFor(id.value)))

  // An offline agent's last reading stopped being true when its heartbeat did, so the page marks it
  // stale rather than showing it as current.
  const telemetry = computed(() => (readingStale.value ? undefined : node.value?.telemetry))
  const usedPercent = computed(() => telemetry.value?.diskUsedPercent ?? null)
  const diskTotalBytes = computed(() => telemetry.value?.diskTotalBytes ?? null)
  // The card's gauge shows used and total, so the tile does too: the used figure is the share of the
  // total the agent reported, not a second measurement.
  const diskUsedBytes = computed(() =>
    (usedPercent.value === null || diskTotalBytes.value === null
      ? null
      : (diskTotalBytes.value * usedPercent.value) / PERCENT),
  )
  const reclaimableBytes = computed(() => telemetry.value?.reclaimableBytes ?? null)

  return {
    node,
    isPending,
    nodeErrored,
    nodeNotFound: computed(() => isNotFoundError(nodeError.value)),
    isOffline,
    isLeader,
    heartbeatAt,
    agentLogsUnavailable,
    agentLogsReason,
    readingStale,
    pressure,
    diskUsedBytes,
    diskTotalBytes,
    reclaimableBytes,
  }
}
