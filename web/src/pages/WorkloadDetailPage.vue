<!--
  - This file is part of Runhold.
  -
  - Copyright (c) 2026 Roberto Leinardi
  -
  - Runhold is free software: you can redistribute it and/or modify
  - it under the terms of the GNU General Public License as published by
  - the Free Software Foundation, either version 3 of the License, or
  - (at your option) any later version.
  -
  - Runhold is distributed in the hope that it will be useful,
  - but WITHOUT ANY WARRANTY; without even the implied warranty of
  - MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
  - GNU General Public License for more details.
  -
  - You should have received a copy of the GNU General Public License
  - along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
  -->

<script setup lang="ts">
import { ref, computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useQuery, useQueryClient } from '@tanstack/vue-query'
import {
  ChevronLeft,
  ScrollText,
  SquareTerminal,
  RotateCcw,
  RefreshCw,
  FileJson,
  Trash2,
  Copy,
  Layers,
  Activity,
  WifiOff,
  MapPin,
  Cpu,
  Tags,
  GitCommitHorizontal,
  History,
  IdCard,
  Info,
} from '@lucide/vue'
import {
  serviceKeys,
  getService,
  inspectService,
  listServiceRefreshHistory,
  listServiceTimeline,
  getServiceStats,
} from '@/api/services'
import { taskKeys, listTasks } from '@/api/tasks'
import { getWorkload, workloadKeys } from '@/api/workloads'
import { parseWorkloadId } from '@/lib/workloadId'
import { useWorkloadInstances } from '@/composables/useWorkloadInstances'
import { auditKeys, listAuditEvents } from '@/api/audit'
import { agentKeys, listAgents } from '@/api/agents'
import { nodeKeys, listNodes } from '@/api/nodes'
import { restartService, deleteService, refreshDigest, refreshWorkloadDigest } from '@/api/mutations'
import { errorMessage } from '@/api/client'
import { toStatus } from '@/lib/statusMap'
import { refreshGate } from '@/lib/refreshGate'
import { releaseStatusLabelKey } from '@/lib/releaseStatus'
import { fmtEventTime, eventKind } from '@/lib/eventFormat'
import { formatCpuPercent, formatMemory, NO_VALUE } from '@/lib/statsFormat'
import { useToast } from '@/composables/useToast'
import { formatRelative } from '@/composables/useTimeFormat'
import ActionBtn from '@/components/detail/ActionBtn.vue'
import DetailActionBar from '@/components/detail/DetailActionBar.vue'
import Section from '@/components/detail/Section.vue'
import KV from '@/components/detail/KV.vue'
import Signal from '@/components/detail/Signal.vue'
import PortsTable from '@/components/detail/PortsTable.vue'
import NetworksTable from '@/components/detail/NetworksTable.vue'
import MountsTable from '@/components/detail/MountsTable.vue'
import ChipList from '@/components/detail/ChipList.vue'
import LogsSupport from '@/components/detail/LogsSupport.vue'
import ContainerWorkloadDetail from '@/components/detail/ContainerWorkloadDetail.vue'
import ReleasePanel from '@/components/detail/ReleasePanel.vue'
import ReleaseBadge from '@/components/ReleaseBadge.vue'
import ForensicsPanel from '@/components/ForensicsPanel.vue'
import RefreshHistoryTable from '@/components/RefreshHistoryTable.vue'
import StatusBadge from '@/components/StatusBadge.vue'
import ConditionBadge from '@/components/ConditionBadge.vue'
import UpdateBadge from '@/components/UpdateBadge.vue'
import TypeChip from '@/components/TypeChip.vue'
import NodeChip from '@/components/NodeChip.vue'
import StaleMarker from '@/components/StaleMarker.vue'
import Skeleton from '@/components/ui/skeleton/Skeleton.vue'
import ConfirmDangerDialog from '@/components/ConfirmDangerDialog.vue'
import DigestRefreshDialog from '@/components/DigestRefreshDialog.vue'
import ComposeRefreshDialog from '@/components/ComposeRefreshDialog.vue'
import { formatDigest } from '@/lib/digest'
import RuntimeDrawer from '@/components/RuntimeDrawer.vue'
import DropdownMenu from '@/components/ui/dropdown-menu/DropdownMenu.vue'
import DropdownMenuTrigger from '@/components/ui/dropdown-menu/DropdownMenuTrigger.vue'
import DropdownMenuContent from '@/components/ui/dropdown-menu/DropdownMenuContent.vue'
import DropdownMenuItem from '@/components/ui/dropdown-menu/DropdownMenuItem.vue'
import DropdownMenuSeparator from '@/components/ui/dropdown-menu/DropdownMenuSeparator.vue'
import { isAgentUnreachable } from '@/composables/useAgentReachability'
import { useSession } from '@/composables/useSession'
import { useConfirmDeepLink } from '@/composables/useConfirmDeepLink'
import { workloadActions } from '@/actions/actionDefs'
import { useShortcutContext } from '@/composables/useShortcutContext'
import { useAuditResultLabel } from '@/composables/useAuditResultLabel'

const route = useRoute()
const router = useRouter()
const { t } = useI18n()

const auditResultLabel = useAuditResultLabel()
const queryClient = useQueryClient()
const toast = useToast()
const { isAdmin } = useSession()
const { watchQueryAction } = useConfirmDeepLink()

const workloadId = computed(() => route.params['workloadId'] as string)

// The id says what this workload is before any request is made, which is what decides the endpoints
// below: a Compose or standalone id resolves on none of the /api/services routes, so asking them is
// four guaranteed 404s and an empty page.
const identity = computed(() => parseWorkloadId(workloadId.value))
const isSwarm = computed(() => identity.value?.kind === 'swarm')
const containerIdentity = computed(() =>
  identity.value && identity.value.kind !== 'swarm' ? identity.value : null,
)

// Swarm keeps its own id: every service endpoint takes it unchanged. The other kinds have none, and
// an empty string here would make each of those requests an unfiltered one rather than a narrower.
const serviceId = computed(() => (isSwarm.value ? workloadId.value : ''))
const showRestartConfirm = ref(false)
const showRemoveConfirm = ref(false)
const showRefreshConfirm = ref(false)
const showComposeRefresh = ref(false)
const showForceRefreshConfirm = ref(false)
const showRuntime = ref(false)
const runtimeTab = ref<'logs' | 'terminal' | 'inspect'>('inspect')
const showTaskDrawer = ref(false)
const taskDrawerId = ref('')
const taskDrawerTitle = ref('')
const actionPending = ref(false)

// The projection: the only source that answers for all three kinds, and what the header, the
// signals and the per-type sections read. The Swarm-specific queries below add what it does not
// carry — inspect, tasks, rollout forensics, refresh history — and only for a Swarm workload.
const { data: workload, isPending: workloadPending, isError: workloadErrored } = useQuery({
  queryKey: computed(() => workloadKeys.detail(workloadId.value)),
  queryFn: ({ signal }) => getWorkload(workloadId.value, signal),
  enabled: computed(() => !!identity.value),
})

// The containers backing a Compose or standalone workload — the same list, through the same query
// keys, that the section grid below reads. Named apart from `instances` further down, which is the
// Swarm task projection this page has always had.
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

// Service detail
const { data: service } = useQuery({
  queryKey: computed(() => serviceKeys.detail(serviceId.value)),
  queryFn: ({ signal }) => getService(serviceId.value, signal),
  enabled: isSwarm,
})

// Service inspect — non-blocking, for extended fields
const { data: serviceInspect } = useQuery({
  queryKey: computed(() => [...serviceKeys.detail(serviceId.value), 'inspect']),
  queryFn: ({ signal }) => inspectService(serviceId.value, signal),
  enabled: isSwarm,
})

// Tasks for this service
const { data: tasksData, isError: tasksErrored } = useQuery({
  queryKey: computed(() => taskKeys.list({ serviceId: serviceId.value })),
  queryFn: ({ signal }) => listTasks({ serviceId: serviceId.value, limit: 50 }, signal),
  enabled: isSwarm,
})

// Audit events — "Recent activity" only; the event timeline has its own merged endpoint.
const { data: auditData } = useQuery({
  queryKey: computed(() => auditKeys.list({ targetId: serviceId.value, limit: 20 })),
  queryFn: ({ signal }) => listAuditEvents({ targetId: serviceId.value, limit: 20 }, signal),
  enabled: isSwarm,
})

// Combined event timeline: audit + task transitions + Docker events + Swarm rollout milestones.
const { data: timelineData, isPending: timelinePending, isError: timelineErrored } = useQuery({
  queryKey: computed(() => serviceKeys.timeline(serviceId.value)),
  queryFn: ({ signal }) => listServiceTimeline(serviceId.value, signal),
  enabled: isSwarm,
})

// On-demand CPU/Mem (v0.5): the agents sample the running replicas per request, so this exists
// only while the page is open. refetchIntervalInBackground stays off by default, which is what
// keeps a backgrounded tab from sampling the cluster forever.
const STATS_POLL_MS = 5000
const { data: statsData, isPending: statsPending, isError: statsErrored } = useQuery({
  queryKey: computed(() => serviceKeys.stats(serviceId.value)),
  queryFn: ({ signal }) => getServiceStats(serviceId.value, signal),
  enabled: isSwarm,
  refetchInterval: STATS_POLL_MS,
})

// Agents for offline detection — data unused here; query kept for background cache warming
useQuery({
  queryKey: agentKeys.list(),
  queryFn: ({ signal }) => listAgents(signal),
})

const { data: refreshHistoryData } = useQuery({
  queryKey: computed(() => serviceKeys.refreshHistory(serviceId.value)),
  queryFn: ({ signal }) => listServiceRefreshHistory(serviceId.value, signal),
  enabled: isSwarm,
})

// Nodes for hostname lookup
const { data: nodesData, isError: nodesErrored } = useQuery({
  queryKey: nodeKeys.list(),
  queryFn: ({ signal }) => listNodes({}, signal),
})

const cpuText = computed(() => (statsPending.value ? NO_VALUE : formatCpuPercent(statsData.value?.cpuPercent)))
const memText = computed(() =>
  statsPending.value ? NO_VALUE : formatMemory(statsData.value?.memoryBytes, statsData.value?.memoryLimitBytes),
)

// Explains an em dash instead of hiding it: a failed sample attempt, no running replica to
// sample, or replicas we could not reach. A fully sampled service needs no note. Error takes
// priority over the pending/stale cache TanStack Query keeps around after a failed refetch —
// otherwise a timeout or HTTP 500 would render identically to "no data yet".
const statsNote = computed(() => {
  if (statsErrored.value) return t('workloads.detail.stats.unavailable')
  const stats = statsData.value
  if (!stats) return null
  if (stats.containers === 0) return t('workloads.detail.stats.noRunning')
  if (stats.sampled >= stats.containers) return null
  return t('workloads.detail.stats.partial', { sampled: stats.sampled, total: stats.containers })
})

// TanStack keeps the last successful sample in cache when a background poll fails, so
// cpuText/memText keep rendering it — statsNote alone (text-only) doesn't mark those figures as
// no-longer-live; this drives a visible marker next to them.
const statsStale = computed(() => statsErrored.value && !!statsData.value)

const tasks = computed(() => tasksData.value?.items ?? [])
const auditEvents = computed(() => auditData.value?.events ?? [])
const timelineEntries = computed(() => timelineData.value?.items ?? [])

// Lane label per entry source. Spelled out rather than interpolated: the i18n lint rule
// rejects dynamic message keys, since they cannot be checked for missing translations.
function timelineSourceLabel(source: string): string {
  switch (source) {
    case 'audit': return t('workloads.detail.timelineSource.audit')
    case 'task': return t('workloads.detail.timelineSource.task')
    case 'swarm': return t('workloads.detail.timelineSource.swarm')
    case 'notify': return t('workloads.detail.timelineSource.notify')
    default: return t('workloads.detail.timelineSource.docker')
  }
}

// Human-readable label for a timeline entry's raw action token. The swarm lane's fixed set of
// Docker rollout states gets exact operator-facing phrasing; every other lane (audit action
// names, notification event names, ad hoc docker "type action" pairs) is open-ended, so those
// fall back to a generic underscore/dot-to-space humanization rather than printing the machine
// token verbatim (e.g. "rollback_started" -> "Rollback started", "service_restart" -> "service
// restart").
function timelineActionLabel(action: string): string {
  switch (action) {
    case 'updating': return t('workloads.detail.timelineAction.updating')
    case 'paused': return t('workloads.detail.timelineAction.paused')
    case 'completed': return t('workloads.detail.timelineAction.completed')
    case 'rollback_started': return t('workloads.detail.timelineAction.rollbackStarted')
    case 'rollback_paused': return t('workloads.detail.timelineAction.rollbackPaused')
    case 'rollback_completed': return t('workloads.detail.timelineAction.rollbackCompleted')
    default: return action.replace(/[_.]/g, ' ')
  }
}
const nodes = computed(() => nodesData.value ?? [])
const refreshRuns = computed(() => refreshHistoryData.value?.items ?? [])

const policySourceLabels: Record<string, string> = {
  label: 'Label',
  inferred: 'Inferred',
  config: 'Config',
  default: 'Default',
}
const policySourceLabel = computed(() => {
  const src = service.value?.policySource
  return src ? (policySourceLabels[src] ?? src) : ''
})

// Unique node IDs from tasks, including retained shutdown/completed history — used for
// placement display, where showing past locations is the point.
const taskNodeIds = computed(() =>
  [...new Set(tasks.value.map(t => t.nodeId).filter(Boolean) as string[])]
)

// Derive node hostnames for placement section
const taskNodeNames = computed(() => {
  const nodeMap = new Map(nodes.value.map(n => [n.nodeId, n]))
  return taskNodeIds.value.map(id => nodeMap.get(id)?.hostname ?? id)
})

// Node IDs of the service's current allocation only (desiredState === 'running'). Retention
// keeps shutdown/replaced tasks in the same list for 7 days; mirrors the backend's agent-offline
// flag (groupServiceNodeIDs in internal/api/services/handler.go) so a service rescheduled off a
// since-recovered-or-removed offline node doesn't keep tripping this off its old task history.
const reachableTaskNodeIds = computed(() =>
  [...new Set(
    tasks.value.filter(t => t.desiredState === 'running').map(t => t.nodeId).filter(Boolean) as string[],
  )]
)
const reachableTaskNodeNames = computed(() => {
  const nodeMap = new Map(nodes.value.map(node => [node.nodeId, node.hostname]))
  return reachableTaskNodeIds.value.map(id => nodeMap.get(id) ?? id)
})

// Backend-confirmed offline, independent of the client-side tasks/nodes queries below (it comes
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
// fallback below, which would otherwise read as "no offline nodes found" — i.e. reachable.
// Reachability is simply unknown in that case, distinct from the backend confirming a node's
// agent is actually offline — see reachabilityUnknown's use in the reason computeds below, which
// must not claim "agent offline" for a state that's merely unconfirmed.
// Only the Swarm shape derives reachability from the tasks/nodes join, so only there can that join
// fail. For a container-backed workload the projection is the whole answer, and reporting "unknown"
// because an unrelated query failed would block actions on a workload nothing is wrong with.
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
  return reachableTaskNodeIds.value.some(id => {
    const node = nodeMap.get(id)
    return isAgentUnreachable(node?.agentStatus)
  })
})

// Single source of truth for "why is this action blocked by reachability" text, shared by every
// action gated on isBlocked (Logs, Terminal, Restart, Refresh, Force Refresh, Remove) so they
// can never drift on whether a query failure (unknown) vs a confirmed offline agent gets
// reported to the operator. Empty string when isBlocked is false. confirmedOffline is checked
// first: a query failure elsewhere on the page is not grounds to walk back a confirmation the
// backend already gave us.
const blockedReason = computed(() => {
  if (!isBlocked.value) return ''
  if (confirmedOffline.value) return t('workloads.detail.actionReason.agentOffline')

  return reachabilityUnknown.value
    ? t('workloads.detail.actionReason.reachabilityUnknown')
    : t('workloads.detail.actionReason.agentOffline')
})

// Restart, Remove and Force refresh dispatch to /api/services/{id}, which only a Swarm workload has
// an id for. Sending an empty one is not a narrower request but an unfiltered one, so those are
// disabled instead.
const swarmOnly = computed(() => !isSwarm.value)
const swarmOnlyReason = computed(() =>
  swarmOnly.value ? t('workloads.detail.actionReason.workloadLevelOnly') : undefined,
)

// Logs, Terminal and Inspect are container-scoped endpoints, so they need a target rather than a
// service id: the Swarm service, or the sole backing container. Why they have none, in one place,
// so the three can never disagree about it — a list that has not arrived yet is not evidence that
// the workload has no single instance, and must not be reported as one.
//
// `instanceScoped` is the multi-instance copy, which differs per action: the instance rows carry
// Logs and Terminal, but no Inspect, so Inspect has to send the operator to Container Detail.
function runtimeTargetReason(instanceScoped: string): string | undefined {
  if (isSwarm.value) return undefined
  // An id that names neither kind resolves to no endpoint at all.
  if (!containerIdentity.value) return t('workloads.detail.actionReason.workloadLevelOnly')
  if (containerInstancesPending.value || !workload.value) {
    return t('workloads.detail.actionReason.notLoaded')
  }
  if (!soleInstance.value) return instanceScoped

  return undefined
}

const instanceActionTargetReason = computed(() =>
  runtimeTargetReason(t('workloads.detail.actionReason.useInstanceActions')),
)
const inspectTargetReason = computed(() =>
  runtimeTargetReason(t('workloads.detail.actionReason.inspectFromInstance')),
)

const logsDisabled = computed(() => !!instanceActionTargetReason.value || isBlocked.value)
const logsReason = computed(
  () => instanceActionTargetReason.value ?? (isBlocked.value ? blockedReason.value : undefined),
)

const inspectDisabled = computed(() => !!inspectTargetReason.value)
const inspectReason = computed(() => inspectTargetReason.value)

// A shell needs a running process to attach to, so the sole instance's own state gates the button
// the same way the instance row's does.
const soleInstanceStopped = computed(
  () => !!soleInstance.value && soleInstance.value.status !== 'running',
)

// Reachability before role, and the same order the instance rows use (InstancesSection's
// terminalReason): the bar button and the row button are the same container on a sole-instance
// workload, and the two must not explain one block two ways.
const terminalDisabled = computed(
  () =>
    !!instanceActionTargetReason.value
    || isBlocked.value
    || !isAdmin.value
    || soleInstanceStopped.value,
)
const terminalReason = computed(() => {
  if (instanceActionTargetReason.value) return instanceActionTargetReason.value
  if (isBlocked.value) return blockedReason.value
  if (!isAdmin.value) return t('workloads.detail.actionReason.adminOnlyAction')
  if (soleInstanceStopped.value) return t('workloads.instances.reason.notRunning')

  return ''
})

// Restart/remove dispatch to admin-only endpoints (server.go's adminRouter group) — gating
// sourced from the shared action def (actions/actionDefs.ts) so the bar and the command
// palette never drift on when a viewer is blocked.
const restartActionDef = workloadActions.find((def) => def.id === 'restart')!
const restartReasonCode = computed(() =>
  restartActionDef.blockedReason(
    { serviceId: serviceId.value, name: service.value?.name ?? '' },
    { isBlocked: isBlocked.value, isAdmin: isAdmin.value },
  ),
)
const restartBlocked = computed(
  () => swarmOnly.value || !!restartReasonCode.value || inFlight.value || actionPending.value,
)
const restartReason = computed(() => {
  if (restartReasonCode.value === 'controllerUnreachable') {
    return t('workloads.detail.actionReason.controllerUnreachable')
  }
  if (swarmOnly.value) return swarmOnlyReason.value
  if (restartReasonCode.value === 'agentOffline') {
    return blockedReason.value
  }
  if (restartReasonCode.value === 'adminOnly') return t('workloads.detail.actionReason.adminOnlyAction')
  if (inFlight.value) return t('workloads.detail.actionReason.inFlight')
  return undefined
})

const removeActionDef = workloadActions.find((def) => def.id === 'remove')!
const removeReasonCode = computed(() =>
  removeActionDef.blockedReason(
    { serviceId: serviceId.value, name: service.value?.name ?? '' },
    { isBlocked: isBlocked.value, isAdmin: isAdmin.value },
  ),
)
const removeBlocked = computed(() => swarmOnly.value || !!removeReasonCode.value)
const removeReason = computed(() => {
  if (removeReasonCode.value === 'controllerUnreachable') {
    return t('workloads.detail.actionReason.controllerUnreachable')
  }
  if (swarmOnly.value) return swarmOnlyReason.value
  if (removeReasonCode.value === 'agentOffline') return blockedReason.value
  if (removeReasonCode.value === 'adminOnly') return t('workloads.detail.actionReason.adminOnlyAction')
  return undefined
})

// Force Refresh has no shared action-def entry (it's a Refresh-menu sub-action, not a
// top-level workload action), so it reuses the same isBlocked/isAdmin/inFlight gate the
// DropdownMenuItem's :disabled already checks, surfaced here as one reason string for its title
// tooltip — mirrors restartReason/removeReason so all four reachability-gated actions never
// disagree on why they're disabled.
const forceRefreshReason = computed(() => {
  if (isBlocked.value) return blockedReason.value
  if (!isAdmin.value) return t('workloads.detail.actionReason.adminOnlyAction')
  if (inFlight.value) return t('workloads.detail.actionReason.inFlight')
  return undefined
})

// Replica display text
const replicaText = computed(() => {
  const running = workload.value?.replicasRunning ?? 0
  const desired = workload.value?.replicasDesired ?? 0

  return `${running}/${desired}`
})

// Mixed images have no single reference to name, so the header says how many are in play instead of
// picking one of them.
const imageLabel = computed(() =>
  workload.value?.imageState === 'mixed'
    ? t('workloads.card.mixedImages', { count: workload.value.imageRefs?.length ?? 0 })
    : workload.value?.imageRef ?? '',
)

// Derive service status from replicas + updateState
// fallow-ignore-next-line complexity
const serviceStatus = computed(() => {
  if (!service.value) return 'pending' as const
  const s = service.value
  const r = s.replicasRunning ?? 0
  const d = s.replicasDesired ?? 0
  if (d === 0) return 'paused' as const
  if (r === d) return 'running' as const
  if (r === 0) return 'failed' as const
  return 'pending' as const
})

const serviceForensics = computed(() => service.value?.forensics ?? null)

// Is an update/rollback in flight? Gates Restart and Refresh digest (ui/workloads.md: "disabled
// while an update/rollback is in flight"). completed/rollback_completed are terminal, not
// in-flight; an absent updateState means the service has no update history at all.
const inFlightUpdateStates = new Set(['updating', 'paused', 'rollback_started', 'rollback_paused'])
const inFlight = computed(() => {
  const state = serviceForensics.value?.updateState
  return !!state && inFlightUpdateStates.has(state)
})

// Dig into inspect response safely
// fallow-ignore-next-line complexity
function inspectGet<T>(path: string[]): T | undefined {
  if (!serviceInspect.value) return undefined
  let cur: unknown = serviceInspect.value
  for (const key of path) {
    if (cur == null || typeof cur !== 'object') return undefined
    cur = (cur as Record<string, unknown>)[key]
  }
  return cur as T
}

// Extract env names (no values) from inspect
const envNames = computed((): string[] => {
  const envArr = inspectGet<string[]>(['Spec', 'TaskTemplate', 'ContainerSpec', 'Env'])
  if (!Array.isArray(envArr)) return []
  return envArr.map(e => e.split('=')[0]).filter(Boolean)
})

// Placement constraints from inspect
const constraints = computed((): string[] => {
  const c = inspectGet<string[]>(['Spec', 'TaskTemplate', 'Placement', 'Constraints'])
  return Array.isArray(c) ? c : []
})

// Log driver from inspect
const logDriver = computed((): string | null => {
  return inspectGet<string>(['Spec', 'TaskTemplate', 'LogDriver', 'Name']) ?? null
})

// Mounts from inspect
const mounts = computed(() => {
  const ms = inspectGet<unknown[]>(['Spec', 'TaskTemplate', 'ContainerSpec', 'Mounts']) ?? []
  // fallow-ignore-next-line complexity
  return ms.map((m: unknown) => {
    const obj = m as Record<string, unknown>
    return {
      type: obj['Type'] as string | undefined,
      src: obj['Source'] as string | undefined,
      dest: obj['Target'] as string | undefined,
      ro: !!(obj['ReadOnly'] as boolean | undefined),
    }
  })
})

// Ports from EndpointSpec
const ports = computed(() => {
  const ps = inspectGet<unknown[]>(['Spec', 'EndpointSpec', 'Ports']) ?? []
  // fallow-ignore-next-line complexity
  return ps.map((p: unknown) => {
    const obj = p as Record<string, unknown>
    return {
      published: obj['PublishedPort'] as number | undefined,
      target: obj['TargetPort'] as number | undefined,
      proto: obj['Protocol'] as string | undefined,
    }
  })
})

// Networks — try TaskTemplate.Networks first, fall back to Spec.Networks
const networks = computed(() => {
  const tns = inspectGet<unknown[]>(['Spec', 'TaskTemplate', 'Networks']) ?? []
  if (tns.length) {
    return tns.map((n: unknown) => {
      const obj = n as Record<string, unknown>
      return { name: obj['Target'] as string ?? '—', ip: undefined }
    })
  }
  return []
})

// Config/secret names (no values)
const configNames = computed((): string[] => {
  const cs = inspectGet<unknown[]>(['Spec', 'TaskTemplate', 'ContainerSpec', 'Configs']) ?? []
  // fallow-ignore-next-line complexity
  return cs.map((c: unknown) => {
    const obj = c as Record<string, unknown>
    const file = obj['File'] as Record<string, unknown> | undefined
    const conf = obj['ConfigName'] as string | undefined
    return file?.['Name'] as string | undefined ?? conf ?? '?'
  })
})

const secretNames = computed((): string[] => {
  const ss = inspectGet<unknown[]>(['Spec', 'TaskTemplate', 'ContainerSpec', 'Secrets']) ?? []
  // fallow-ignore-next-line complexity
  return ss.map((s: unknown) => {
    const obj = s as Record<string, unknown>
    const file = obj['File'] as Record<string, unknown> | undefined
    const sname = obj['SecretName'] as string | undefined
    return file?.['Name'] as string | undefined ?? sname ?? '?'
  })
})

// Uptime / age formatting
// fallow-ignore-next-line complexity
function fmtUptime(startedAt: string | null | undefined): string {
  if (!startedAt) return '—'
  const ms = Date.now() - new Date(startedAt).getTime()
  if (ms < 0) return '—'
  const s = Math.floor(ms / 1000)
  if (s < 60) return `${s}s`
  const m = Math.floor(s / 60)
  if (m < 60) return `${m}m`
  const h = Math.floor(m / 60)
  if (h < 24) return `${h}h`
  return `${Math.floor(h / 24)}d`
}

// Format ISO date for display
function fmtDate(d: string | null | undefined): string {
  if (!d) return '—'
  return new Date(d).toLocaleString()
}

// Compute signals array (most-urgent first)
// fallow-ignore-next-line complexity
const signals = computed(() => {
  if (!service.value) return []
  const result: Array<{ variant: 'danger' | 'warn' | 'info' | 'ok'; title: string; body: string }> = []
  if (isBlocked.value) {
    const node = taskNodeNames.value[0] ?? '?'
    result.push(!confirmedOffline.value && reachabilityUnknown.value
      ? { variant: 'warn', title: t('workloads.detail.signals.reachabilityUnknown.title'), body: t('workloads.detail.signals.reachabilityUnknown.body', { node }) }
      : { variant: 'warn', title: t('workloads.detail.signals.agentOffline.title'), body: t('workloads.detail.signals.agentOffline.body', { node }) })
  }
  if (serviceStatus.value === 'failed') {
    result.push({ variant: 'danger', title: t('workloads.detail.signals.failed.title'), body: t('workloads.detail.signals.failed.body', { running: service.value.replicasRunning ?? 0, desired: service.value.replicasDesired ?? 0 }) })
  }
  if (inFlight.value) {
    result.push({ variant: 'info', title: t('workloads.detail.signals.updating.title'), body: t('workloads.detail.signals.updating.body') })
  }
  if (logDriver.value && !['json-file', 'journald', 'local', ''].includes(logDriver.value)) {
    result.push({ variant: 'warn', title: t('workloads.detail.signals.unsupportedLogDriver.title'), body: t('workloads.detail.signals.unsupportedLogDriver.body', { driver: logDriver.value }) })
  }
  return result
})

// Identity KV rows
// fallow-ignore-next-line complexity
const identityRows = computed(() => {
  const svc = service.value
  if (!svc) return []
  return [
    { k: t('workloads.detail.fields.serviceId'), v: svc.serviceId, mono: true },
    svc.labels?.['com.docker.compose.service'] ? { k: t('workloads.detail.fields.composeService'), v: svc.labels['com.docker.compose.service'], mono: true } : null,
    svc.labels?.['com.docker.compose.project'] ? { k: t('workloads.detail.fields.composeProject'), v: svc.labels['com.docker.compose.project'], mono: true } : null,
    svc.stackName ? { k: t('workloads.detail.fields.stack'), v: svc.stackName, mono: true } : null,
    // runhold.group, from the projection rather than the label blob: both say the same thing, and
    // reading the one the API lifted keeps the vocabulary in one place.
    workload.value?.group ? { k: t('workloads.detail.fields.group'), v: workload.value.group } : null,
    { k: t('workloads.detail.fields.created'), v: fmtDate(svc.collectedAt), mono: true },
  ].filter(Boolean) as { k: string; v: string | null; mono?: boolean }[]
})

// Placement KV rows
// fallow-ignore-next-line complexity
const placementRows = computed(() => {
  const svc = service.value
  if (!svc) return []
  const modeLabel = svc.mode === 'global' ? 'Global' : svc.mode?.endsWith('-job') ? 'Job (run-to-completion)' : 'Replicated'
  return [
    { k: t('workloads.detail.fields.mode'), v: modeLabel },
    { k: t('workloads.detail.fields.replicas'), v: replicaText.value, mono: true },
    { k: t('workloads.detail.fields.platform'), v: null, mono: true },
    { k: t('workloads.detail.fields.updateState'), v: svc.updateState ?? '—' },
  ]
})

// The release answer in one phrase, beside the update state it is deliberately separate from: one
// says whether the tag this workload runs has moved, the other whether a different version exists.
// An unknown status is shown verbatim rather than as a blank row — this build may simply be older
// than the controller that sent it.
const releaseStateLabel = computed(() => {
  const status = service.value?.release?.status
  if (!status) return null

  const key = releaseStatusLabelKey(status)

  // eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys
  return key ? t(key) : status
})

// Whether the server's refusal is the major and nothing else. The state is read from the workload
// projection rather than the service, so a Compose workload on major-available is told the same
// thing a Swarm one is — service.value is null for every non-Swarm kind.
const majorIsTheOnlyRefusal = computed(() =>
  workload.value?.updateState === 'major-available'
  && !workload.value?.stale
  && workload.value?.imageState !== 'mixed',
)

const refreshableStates = new Set(['update-available', 'semver-pinned', 'monitor'])

// Which refresh operation this workload gets and whether it may be offered — the same gate the
// workload card runs, so the two surfaces cannot disagree about a refusal or dispatch to different
// endpoints. Everything after the gate is the Swarm update-state matrix, which has no Compose
// analogue: a Compose refresh is refused by facts about the node, all of which the server already
// stated.
const gate = computed(() => (workload.value
  ? refreshGate({
    workload: workload.value,
    isAdmin: isAdmin.value,
    inFlight: inFlight.value,
  })
  : null))

// fallow-ignore-next-line complexity
const refreshBlocked = computed(() => {
  // Nothing has been projected yet, so there is nothing to authorize. The action bar this gates is
  // not rendered either, but a deep link can reach the confirmation before the query resolves.
  if (!gate.value) return t('workloads.detail.actionReason.notLoaded')

  switch (gate.value.code) {
    case 'server':
      // The server refuses a major-available workload with a sentence of its own, and the matrix
      // copy says the same thing in the words every disabled-action tooltip uses
      // (ui/actions-and-edge-cases.md), so that one is shown instead. It is the matrix key the plan
      // calls refresh.blocked.majorAvailable, kept under actionReason where every sibling reason
      // lives.
      //
      // Only when the major really is the reason, though: derive.go refuses a mixed or stale
      // workload first, and those refusals clear on their own. Replacing one of them with "already
      // current" would tell an operator nothing is wrong while a node is unreachable.
      return majorIsTheOnlyRefusal.value
        ? t('workloads.detail.actionReason.majorAvailable')
        : gate.value.serverReason
    // refresh-digest dispatches to an admin-only endpoint (server.go's adminRouter group) — without
    // this check the button renders enabled for a viewer, who then gets a 403 on click.
    case 'adminOnly':
      return t('workloads.detail.actionReason.adminOnlyAction')
    case 'inFlight':
      return t('workloads.detail.actionReason.inFlight')
    case 'noCommand':
      return t('workloads.detail.actionReason.refreshNoCommand')
    case 'unsupportedType':
      return t('workloads.detail.actionReason.workloadLevelOnly')
    default:
      break
  }

  if (gate.value.kind === 'compose') return null

  const state = service.value?.updateState
  if (!state) return t('workloads.detail.actionReason.noCheckYet')
  if (state === 'update-available') return null
  if (state === 'current') return t('workloads.detail.actionReason.alreadyCurrent')
  // Reachable when the two queries behind this page disagree — the workload projection fetched
  // before the release row was written, the service after, which is the straddle the scan run that
  // first detects a major produces. Without this case the state falls through to the registry-error
  // sentence and blames a registry that is working.
  if (state === 'major-available') return t('workloads.detail.actionReason.majorAvailable')
  if (state === 'auth-failed') return t('workloads.detail.actionReason.authFailed')
  if (state === 'semver-pinned' || state === 'monitor') return t('workloads.detail.actionReason.policyPin')
  if (state === 'pinned') return t('workloads.detail.actionReason.digestPinned')
  return t('workloads.detail.actionReason.notOverrideEligible')
})

const refreshRequiresOverride = computed(() => {
  const state = service.value?.updateState
  return !!state && state !== 'update-available' && refreshableStates.has(state)
})

type ConfirmAction = 'refresh-digest' | 'restart' | 'remove'

function parseConfirmAction(raw: string): ConfirmAction | null {
  if (raw === 'refresh-digest' || raw === 'restart' || raw === 'remove') return raw
  return null
}

// Command palette / notifier deep links (?confirm=…) — open the same confirmation surface as
// the action bar buttons, never execute directly (command-search.md). Every confirm action on
// this page (restart/remove/refresh-digest) dispatches to an admin-only endpoint (server.go's
// adminRouter group), so the whole watch is gated on isAdmin — a pasted/bookmarked link must
// not open a confirmation a viewer's Confirm click would just 403 on.
// A deep-linked action opens the same confirmation the action bar would, or nothing at all when
// that action is unavailable — it never silently degrades into a different one.
function openDeepLinkedConfirm(action: ConfirmAction) {
  if (action === 'refresh-digest') {
    if (!refreshBlocked.value && !isBlocked.value) openRefreshConfirm()

    return
  }

  // Restart and remove still dispatch to service endpoints, so both need a service id.
  if (!service.value) return

  if (action === 'restart' && !isBlocked.value && !inFlight.value) showRestartConfirm.value = true
  if (action === 'remove') showRemoveConfirm.value = true
}

// Ready when everything the handler above reads has arrived: the projection always, and the service
// as well for a Swarm workload, whose restart, remove and refresh all still read it. Waiting on the
// service unconditionally would leave a Compose workload's refresh link doing nothing forever, since
// no service is coming; not waiting on it at all is worse than it looks — the two queries race, and
// a link that fires first opens nothing while useConfirmDeepLink strips the param regardless, so the
// action is lost with no retry and a reload cannot repeat it.
watchQueryAction(
  'confirm',
  parseConfirmAction,
  () => !!workload.value && (!isSwarm.value || !!service.value) && isAdmin.value,
  openDeepLinkedConfirm,
)

type RuntimeParam = 'logs' | 'terminal' | 'inspect'

function parseRuntimeParam(raw: string): RuntimeParam | null {
  if (raw === 'logs' || raw === 'terminal' || raw === 'inspect') return raw
  return null
}

// Command palette deep link (?runtime=…) — opens the same drawer tab the action bar buttons open.
//
// Readiness is per kind, because what the drawer opens on differs: a Swarm workload waits for its
// service, a container-backed one for the list that names its sole instance. Waiting on the service
// for both left the link permanently unready on a Compose or standalone workload, so it never fired
// and `?runtime=` sat in the URL doing nothing. Firing early is the opposite hazard: a link that
// runs is consumed whether or not a guard below turns it away, so both kinds also wait on the
// projection, which is where the stale flag those guards read comes from.
watchQueryAction(
  'runtime',
  parseRuntimeParam,
  () => !!workload.value && (isSwarm.value ? !!service.value : !containerInstancesPending.value),
  (tab) => {
    if (tab === 'terminal' && terminalDisabled.value) return
    if (tab === 'logs' && logsDisabled.value) return
    if (tab === 'inspect' && inspectDisabled.value) return
    openRuntime(tab)
  },
)

// Instances rows from tasks
const instances = computed(() => tasks.value.map(task => task))

const removeDialogUsedBy = computed(() =>
  tasks.value
    .filter(tk => tk.containerId)
    .map(tk => ({ id: tk.containerId!, label: tk.containerId!.slice(0, 12), href: `/containers/${tk.containerId}` })),
)

const removeDialogLastSeen = computed<{ timestamp: string; relative: string } | null>(() => {
  const ts = tasks.value.reduce<string | null>(
    (best, tk) => (tk.startedAt && (!best || tk.startedAt > best) ? tk.startedAt : best),
    null,
  )
  return ts ? { timestamp: ts, relative: formatRelative(ts) } : null
})

// Activity rows (top 5)
const activityEvents = computed(() => auditEvents.value.slice(0, 5))

const isProtected = computed(() => service.value?.labels?.['runhold.protect'] === 'true')

// fallow-ignore-next-line complexity
async function handleRestart() {
  if (inFlight.value) return
  actionPending.value = true
  try {
    await restartService(serviceId.value)
    toast.success(t('toast.workload.restartStarted', { name: service.value?.name ?? serviceId.value }), {
      actionLabel: t('common.action.viewInActivity'),
      actionTo: '/activity',
    })
    void queryClient.invalidateQueries({ queryKey: serviceKeys.detail(serviceId.value) })
    void queryClient.invalidateQueries({ queryKey: serviceKeys.timeline(serviceId.value) })
    void queryClient.invalidateQueries({ queryKey: auditKeys.all })
  } catch (err) {
    toast.error(errorMessage(err, t('toast.workload.restartError', { name: service.value?.name ?? serviceId.value })))
  } finally {
    actionPending.value = false
  }
}

async function confirmRestart() {
  showRestartConfirm.value = false
  await handleRestart()
}

// fallow-ignore-next-line complexity
async function handleRemove() {
  showRemoveConfirm.value = false
  actionPending.value = true
  try {
    await deleteService(serviceId.value)
    toast.success(t('toast.workload.removeSuccess', { name: service.value?.name ?? serviceId.value }))
    void queryClient.invalidateQueries({ queryKey: serviceKeys.all })
    await router.push('/workloads')
  } catch (err) {
    toast.error(errorMessage(err, t('toast.workload.removeError', { name: service.value?.name ?? serviceId.value })))
  } finally {
    actionPending.value = false
  }
}

const refreshName = computed(() => workload.value?.name ?? service.value?.name ?? workloadId.value)

// fallow-ignore-next-line complexity
async function handleRefreshDigest(override = false) {
  if (override) {
    showForceRefreshConfirm.value = false
  } else {
    showRefreshConfirm.value = false
  }
  if (inFlight.value) return
  actionPending.value = true
  try {
    // Two operations behind one label: a Swarm refresh re-resolves the tag into the service spec
    // Docker then rolls out, a Compose one runs the pinned plugin on the node that owns the project.
    // A Compose workload's id resolves on no service endpoint, so the branch is not cosmetic.
    if (gate.value?.kind === 'compose') {
      await refreshWorkloadDigest(workloadId.value)
    } else {
      await refreshDigest(serviceId.value, override)
    }

    toast.success(t('toast.workload.digestRefresh.success', { name: refreshName.value }), {
      actionLabel: t('common.action.viewInActivity'),
      actionTo: '/activity',
    })

    if (serviceId.value) {
      void queryClient.invalidateQueries({ queryKey: serviceKeys.detail(serviceId.value) })
      void queryClient.invalidateQueries({ queryKey: serviceKeys.timeline(serviceId.value) })
    }

    void queryClient.invalidateQueries({ queryKey: workloadKeys.detail(workloadId.value) })
    void queryClient.invalidateQueries({ queryKey: auditKeys.all })
  } catch (err) {
    toast.error(errorMessage(err, t('toast.workload.digestRefresh.failed', { name: refreshName.value })))
  } finally {
    actionPending.value = false
  }
}

// The Compose confirmation is a separate surface from the Swarm one: what it shows is the exact
// command the node will run, which the Swarm dialog has no analogue for.
async function confirmComposeRefresh() {
  showComposeRefresh.value = false
  await handleRefreshDigest(false)
}

// Which confirmation the Refresh digest button opens. Both are dangerous-action preflights; they
// differ in what they can honestly state, because the two operations differ.
function openRefreshConfirm() {
  if (gate.value?.kind === 'compose') {
    showComposeRefresh.value = true

    return
  }

  showRefreshConfirm.value = true
}

// An instance's logs, terminal and inspect are the container's, not the service's: the drawer below
// is opened against that container id rather than the workload. The rows emit only 'logs' and
// 'terminal'; 'inspect' arrives from the action bar of a sole-instance workload, which has the same
// container to show.
const instanceRuntime = ref<{ containerId: string; name: string; tab: RuntimeParam } | null>(null)

function openInstanceRuntime(payload: { containerId: string; name: string; tab: RuntimeParam }) {
  instanceRuntime.value = payload
}

function openRuntime(tab: RuntimeParam) {
  // A container-backed workload with exactly one instance has a runtime target after all, and it is
  // that container — the service drawer would have nothing to open. Null for a Swarm workload by
  // construction, so the service path below is untouched.
  const one = soleInstance.value

  if (one) {
    openInstanceRuntime({ containerId: one.containerId, name: one.name.replace(/^\//, ''), tab })

    return
  }

  runtimeTab.value = tab
  showRuntime.value = true
}

// The letter shortcuts for this workload (docs/features/ui/keyboard-shortcuts.md). Bound rather
// than registered once: an action that is blocked — agent offline, viewer role, a refresh already
// in flight — is left out entirely, and that changes while the page is open, so the binding is
// re-made whenever the gating does.
//
// R, D and X open their confirmation rather than dispatching. A keystroke is easy to fire by
// accident, and these three restart, re-resolve and delete things; the deep-link path already
// treats a non-pointer trigger this way (command-search.md: the palette opens the confirmation, it
// never executes), and the shortcut is the same kind of trigger.
useShortcutContext().bindActions(() => ({
  entityType: 'workload',
  defs: workloadActions,
  actions: {
    ...(logsDisabled.value ? {} : { L: () => openRuntime('logs') }),
    ...(terminalDisabled.value ? {} : { T: () => openRuntime('terminal') }),
    ...(inspectDisabled.value ? {} : { I: () => openRuntime('inspect') }),
    ...(restartBlocked.value ? {} : { R: () => { showRestartConfirm.value = true } }),
    ...(refreshBlocked.value || isBlocked.value || actionPending.value
      ? {}
      : { D: openRefreshConfirm }),
    ...(removeBlocked.value ? {} : { X: () => { showRemoveConfirm.value = true } }),
  },
}))

async function handleCopyId() {
  // The workload id, not the service id: for the two derived kinds the service id is empty, and
  // this id is what every link and future endpoint takes.
  await navigator.clipboard.writeText(workloadId.value)
  toast.success(t('toast.workload.idCopied'))
}

</script>

<template>
  <div class="detail-page">
    <!-- Sticky identity + action band -->
    <div class="detail-band">
      <button
        class="back-btn"
        @click="router.push('/workloads')"
      >
        <ChevronLeft :size="15" /> {{ t('workloads.detail.back') }}
      </button>
      <div class="detail-head">
        <!-- The header reads the projection, which answers for all three kinds. The Swarm sections
             below still read the service, which only a Swarm workload has. -->
        <div
          v-if="workload"
          class="dh-main"
        >
          <h1>
            {{ workload.name }}
            <TypeChip
              :workload-type="workload.type"
              size="lg"
            />
          </h1>
          <div class="wl-substatus">
            <StatusBadge :status="workload.status" />
            <span class="sep">·</span>
            <span class="mono">{{ replicaText }}</span>
            <span class="sep">·</span>
            <span class="mono img">{{ imageLabel }}</span>
            <UpdateBadge
              :update-status="workload.updateState ?? undefined"
              :decision="workload.updateDecision ?? undefined"
              :reason="workload.updateReason ?? undefined"
            />
            <ConditionBadge
              v-for="flag in workload.flags"
              :key="flag"
              :type="flag"
            />
            <StaleMarker
              :last-seen-at="service?.collectedAt"
              :stale="isBlocked"
            />
          </div>
          <!-- The runhold.description label, verbatim. It sits in the header rather than in a KV
               row because it is the one field that says what this workload is for, and reads as
               prose next to the name it describes. Read-only: the declaration owns it. -->
          <p
            v-if="workload.description"
            class="wl-description"
          >
            {{ workload.description }}
          </p>
        </div>
        <div
          v-else-if="workloadPending"
          class="title-skel"
        />

        <!-- Action bar -->
        <DetailActionBar
          v-if="workload"
          :label="t('workloads.detail.actionsAriaLabel', { name: workload.name })"
        >
          <!-- Repeated as the action the mobile bar keeps visible: reading logs changes nothing,
               which is the property a button pinned above the thumb needs. -->
          <template #primary>
            <ActionBtn
              :icon="ScrollText"
              :label="t('workloads.detail.action.logs')"
              :disabled="logsDisabled"
              :reason="logsReason"
              @click="openRuntime('logs')"
            />
          </template>

          <span class="detail-actionbar__wide-copy">
            <ActionBtn
              :icon="ScrollText"
              :label="t('workloads.detail.action.logs')"
              :disabled="logsDisabled"
              :reason="logsReason"
              @click="openRuntime('logs')"
            />
          </span>
          <ActionBtn
            :icon="SquareTerminal"
            :label="t('workloads.detail.action.terminal')"
            :disabled="terminalDisabled"
            :reason="terminalReason"
            @click="openRuntime('terminal')"
          />
          <ActionBtn
            :icon="RotateCcw"
            :label="t('workloads.detail.action.restart')"
            :disabled="restartBlocked"
            :reason="restartReason"
            @click="handleRestart"
          />
          <ActionBtn
            :icon="RefreshCw"
            :label="t('workloads.detail.action.refreshDigest')"
            primary
            :disabled="!!refreshBlocked || isBlocked || actionPending"
            :reason="refreshBlocked ?? (isBlocked ? blockedReason : undefined)"
            @click="openRefreshConfirm"
          />
          <ActionBtn
            :icon="FileJson"
            :label="t('workloads.detail.action.inspect')"
            :disabled="inspectDisabled"
            :reason="inspectReason"
            @click="openRuntime('inspect')"
          />
          <DropdownMenu>
            <DropdownMenuTrigger as-child>
              <button
                class="btn secondary icon"
                :aria-label="t('workloads.detail.action.moreActions')"
              >
                <!-- eslint-disable-next-line @intlify/vue-i18n/no-raw-text -->
                <span class="more-glyph">···</span>
              </button>
            </DropdownMenuTrigger>
            <DropdownMenuContent>
              <DropdownMenuItem @click="handleCopyId">
                <Copy :size="15" /> {{ t('workloads.detail.action.copyId') }}
              </DropdownMenuItem>
              <DropdownMenuItem
                v-if="refreshRequiresOverride"
                :disabled="isBlocked || actionPending || inFlight || !isAdmin"
                :title="forceRefreshReason"
                @click="showForceRefreshConfirm = true"
              >
                <RefreshCw :size="15" /> {{ t('workloads.detail.action.forceRefresh') }}
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem
                class="item-danger"
                :disabled="removeBlocked"
                :title="removeReason"
                @click="showRemoveConfirm = true"
              >
                <Trash2 :size="15" /> {{ t('workloads.detail.action.remove') }}
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </DetailActionBar>
      </div>
    </div>

    <!-- An id that does not decode, or one no workload answers to any more. Checked before the
         loading state: a malformed id never starts a request, so its query stays "pending" forever
         and would leave a skeleton spinning at a page that is never going to load. -->
    <div
      v-if="!identity || workloadErrored"
      class="wd-missing"
    >
      {{ t('workloads.detail.notFound') }}
    </div>

    <!-- Loading -->
    <div
      v-else-if="workloadPending"
      class="skel-page"
    />

    <!-- Compose service or standalone container: its own grid, reading containers rather than a
         service. -->
    <ContainerWorkloadDetail
      v-else-if="containerIdentity && workload"
      :workload="workload"
      :identity="containerIdentity"
      :blocked="isBlocked"
      :blocked-reason="blockedReason || undefined"
      @open-runtime="openInstanceRuntime"
    />

    <template v-else-if="service">
      <!-- Signal stack -->
      <div
        v-if="signals.length"
        class="signal-stack"
      >
        <Signal
          v-for="(sig, i) in signals"
          :key="i"
          :variant="sig.variant"
          :title="sig.title"
        >
          {{ sig.body }}
        </Signal>
      </div>

      <!-- Section grid -->
      <div class="wd-grid">
        <!-- Image & update (col-8) -->
        <div class="col-8">
          <Section :title="t('workloads.detail.sections.imageUpdate')">
            <template #icon>
              <Layers :size="16" />
            </template>
            <template #right>
              <UpdateBadge
                :update-status="service.updateState ?? undefined"
                :decision="service.decision ?? undefined"
                :reason="service.reason ?? undefined"
                :from="service.release?.runningTag"
                :to="service.release?.latestMajor"
              />
              <!-- Beside the update badge, never replacing it: one says what Runhold may do to the
                   declared reference, the other only what upstream published. Suppressed for
                   major-available, where the update badge already names the newer version. -->
              <ReleaseBadge
                v-if="service.updateState !== 'major-available'"
                :release="service.release"
              />
            </template>
            <div class="digest">
              <div class="digline">
                <span class="tag">{{ t('workloads.detail.fields.declaredRef') }}</span>
                <span
                  class="hash mono"
                  :class="{ faint: !service.imageRef || service.imageRef === '—' }"
                >{{ service.imageRef && service.imageRef !== '—' ? service.imageRef : t('workloads.detail.fields.noDeclaredRef') }}</span>
              </div>
              <div class="digline">
                <span class="tag">{{ t('workloads.detail.fields.running') }}</span>
                <span class="hash mono faint">{{ formatDigest(service.imageDigest) }}</span>
              </div>
              <div
                v-if="service.policySource"
                class="digline"
              >
                <span class="tag">{{ t('workloads.detail.fields.policySource') }}</span>
                <span class="hash faint">{{ policySourceLabel }}</span>
              </div>
              <div
                v-if="service.reason"
                class="digline"
              >
                <span class="tag">{{ t('workloads.detail.fields.reason') }}</span>
                <span class="hash faint">{{ service.reason }}</span>
              </div>
              <div
                v-if="releaseStateLabel"
                class="digline"
              >
                <span class="tag">{{ t('workloads.detail.fields.releaseState') }}</span>
                <span class="hash faint">{{ releaseStateLabel }}</span>
              </div>
            </div>
            <ReleasePanel :release="service.release" />
            <div
              class="scope"
              style="margin-top: var(--space-3-5)"
            >
              <WifiOff
                :size="14"
                style="color: var(--ok); flex: none; margin-top: 1px"
              />
              {{ t('workloads.detail.iacNote') }}
            </div>
          </Section>
        </div>

        <!-- Identity & ownership (col-4) -->
        <div class="col-4">
          <Section :title="t('workloads.detail.sections.identity')">
            <template #icon>
              <IdCard :size="16" />
            </template>
            <KV :rows="identityRows" />
          </Section>
        </div>

        <!-- Update & rollback forensics (col-12) -->
        <div class="col-12">
          <Section :title="t('workloads.detail.sections.forensics')">
            <template #icon>
              <Activity :size="16" />
            </template>
            <ForensicsPanel :forensics="serviceForensics" />
          </Section>
        </div>

        <!-- Digest refresh history (col-12) -->
        <div class="col-12">
          <Section :title="t('workloads.refreshHistory.sectionTitle')">
            <template #icon>
              <RefreshCw :size="16" />
            </template>
            <RefreshHistoryTable :runs="refreshRuns" />
          </Section>
        </div>

        <!-- Placement (col-4) -->
        <div class="col-4">
          <Section :title="t('workloads.detail.sections.placement')">
            <template #icon>
              <MapPin :size="16" />
            </template>
            <KV :rows="placementRows" />
            <!-- Node chips from task nodeIds -->
            <div
              v-if="taskNodeIds.length"
              style="margin-top: var(--space-3)"
            >
              <div class="section-label">
                {{ t('workloads.detail.fields.nodes') }}
              </div>
              <div
                class="chiplist"
                style="margin-top: var(--space-1-5)"
              >
                <NodeChip
                  v-for="nodeId in taskNodeIds"
                  :key="nodeId"
                  :node-id="nodeId"
                />
              </div>
            </div>
            <!-- Constraints -->
            <div
              v-if="constraints.length"
              style="margin-top: var(--space-3)"
            >
              <div class="section-label">
                {{ t('workloads.detail.fields.constraints') }}
              </div>
              <div
                class="chiplist"
                style="margin-top: var(--space-1-5)"
              >
                <span
                  v-for="c in constraints"
                  :key="c"
                  class="speckip"
                ><span class="ck mono">{{ c }}</span></span>
              </div>
            </div>
          </Section>
        </div>

        <!-- Runtime resources (col-8) -->
        <div class="col-8">
          <Section :title="t('workloads.detail.sections.runtime')">
            <template #icon>
              <Cpu :size="16" />
            </template>
            <!-- CPU/Mem: sampled on demand while this page is open (v0.5) -->
            <div class="rt-summary">
              <div class="rt-stat">
                <div class="rk">
                  {{ t('workloads.detail.fields.cpuPct') }}
                  <StaleMarker
                    v-if="statsStale"
                    :stale="true"
                    :last-seen-at="statsData?.sampledAt"
                  />
                </div>
                <div
                  class="rv mono"
                  :class="{ faint: cpuText === '—' }"
                >
                  {{ cpuText }}
                </div>
              </div>
              <div class="rt-stat">
                <div class="rk">
                  {{ t('workloads.detail.fields.memUsage') }}
                  <StaleMarker
                    v-if="statsStale"
                    :stale="true"
                    :last-seen-at="statsData?.sampledAt"
                  />
                </div>
                <div
                  class="rv mono"
                  :class="{ faint: memText === '—' }"
                >
                  {{ memText }}
                </div>
              </div>
              <div class="rt-stat">
                <div class="rk">
                  {{ t('workloads.detail.fields.ports') }}
                </div>
                <div class="rv mono">
                  {{ ports.length || '—' }}
                </div>
              </div>
              <div class="rt-stat">
                <div class="rk">
                  {{ t('workloads.detail.fields.mounts') }}
                </div>
                <div class="rv mono">
                  {{ mounts.length || '—' }}
                </div>
              </div>
            </div>
            <div
              v-if="statsNote"
              class="spec-note"
              style="margin-bottom: var(--space-3)"
            >
              <Info :size="13" />
              <span>{{ statsNote }}</span>
            </div>
            <div class="rt-grid">
              <div>
                <div class="section-label">
                  {{ t('detail.ports.published') }}
                </div>
                <PortsTable :ports="ports" />
              </div>
              <div>
                <div class="section-label">
                  {{ t('detail.networks.name') }}
                </div>
                <NetworksTable :networks="networks" />
              </div>
              <div class="rt-wide">
                <div class="section-label">
                  {{ t('detail.mounts.type') }}
                </div>
                <MountsTable :mounts="mounts" />
              </div>
            </div>
          </Section>
        </div>

        <!-- Configuration metadata (col-6) -->
        <div class="col-6">
          <Section :title="t('workloads.detail.sections.configuration')">
            <template #icon>
              <Tags :size="16" />
            </template>
            <div class="section-label">
              {{ t('workloads.detail.config.labelsHeading') }}
            </div>
            <ChipList
              :items="service.labels ?? {}"
              kind="label"
              :empty="t('detail.empty.noLabels')"
            />
            <div
              class="section-label"
              style="margin-top: var(--space-3-5)"
            >
              {{ t('workloads.detail.config.envHeading') }} <span class="faint">{{ t('workloads.detail.config.envRedactedNote') }}</span>
            </div>
            <ChipList
              :items="envNames"
              kind="env"
              :redacted="true"
              :empty="t('detail.empty.noEnv')"
            />
            <template v-if="configNames.length || secretNames.length">
              <div
                class="section-label"
                style="margin-top: var(--space-3-5)"
              >
                {{ t('workloads.detail.config.configsSecretsHeading') }} <span class="faint">{{ t('workloads.detail.config.configsSecretsNote') }}</span>
              </div>
              <div class="chiplist">
                <span
                  v-for="c in configNames"
                  :key="c"
                  class="speckip"
                ><span class="ck mono">{{ c }}</span></span>
                <span
                  v-for="s in secretNames"
                  :key="s"
                  class="speckip"
                ><span class="ck mono">{{ s }}</span></span>
              </div>
            </template>
          </Section>
        </div>

        <!-- Logs support (col-6) -->
        <div class="col-6">
          <Section :title="t('workloads.detail.sections.logs')">
            <template #icon>
              <ScrollText :size="16" />
            </template>
            <LogsSupport
              :driver="logDriver"
              :blocked="isBlocked"
              @open-logs="openRuntime('logs')"
            />
          </Section>
        </div>

        <!-- Instances (col-12) -->
        <div class="col-12">
          <Section
            :title="t('workloads.detail.sections.instances')"
            :count="instances.length"
            :pad="false"
          >
            <template #icon>
              <Layers :size="16" />
            </template>
            <div class="tbl-wrap">
              <table class="tbl flip instances-tbl">
                <thead>
                  <tr>
                    <th>{{ t('workloads.detail.tableHeaders.instance') }}</th>
                    <th>{{ t('workloads.detail.tableHeaders.node') }}</th>
                    <th>{{ t('workloads.detail.tableHeaders.state') }}</th>
                    <th>{{ t('workloads.detail.tableHeaders.health') }}</th>
                    <th class="num">
                      {{ t('workloads.detail.tableHeaders.uptime') }}
                    </th>
                    <th>{{ t('workloads.detail.tableHeaders.digest') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr
                    v-for="task in instances"
                    :key="task.taskId"
                    class="rowlink"
                    tabindex="0"
                    role="button"
                    @click="task.containerId ? router.push({ name: 'container-detail', params: { containerId: task.containerId } }) : (taskDrawerId = task.taskId, taskDrawerTitle = `${service.name}.${task.slot ?? '?'}`, showTaskDrawer = true)"
                    @keydown.enter="task.containerId ? router.push({ name: 'container-detail', params: { containerId: task.containerId } }) : (taskDrawerId = task.taskId, taskDrawerTitle = `${service.name}.${task.slot ?? '?'}`, showTaskDrawer = true)"
                    @keydown.space.prevent="task.containerId ? router.push({ name: 'container-detail', params: { containerId: task.containerId } }) : (taskDrawerId = task.taskId, taskDrawerTitle = `${service.name}.${task.slot ?? '?'}`, showTaskDrawer = true)"
                  >
                    <th
                      scope="row"
                      class="rowhead mono"
                      data-label="Instance"
                    >
                      <!-- eslint-disable-next-line @intlify/vue-i18n/no-raw-text -->
                      {{ service.name }}.{{ task.slot ?? '?' }}
                      <span
                        v-if="!task.containerId"
                        class="inst-tag"
                        :title="t('workloads.detail.noTasks')"
                      >{{ t('workloads.detail.instances.taskBadge') }}</span>
                    </th>
                    <td data-label="Node">
                      <NodeChip
                        v-if="task.nodeId"
                        :node-id="task.nodeId"
                      />
                      <span
                        v-else
                        class="faint"
                      >—</span>
                    </td>
                    <td data-label="State">
                      <StatusBadge :status="toStatus(task.currentState)" />
                      <span
                        v-if="task.desiredState && task.desiredState !== task.currentState"
                        class="desired-diff"
                      >{{ t('workloads.detail.instances.desiredDiff', { state: task.desiredState }) }}</span>
                    </td>
                    <td data-label="Health">
                      <span
                        v-if="task.error"
                        class="mono err-text"
                      >{{ task.error }}</span>
                      <span
                        v-else-if="task.exitCode != null"
                        class="mono"
                      >{{ t('workloads.detail.instances.exitCode', { code: task.exitCode }) }}</span>
                      <span
                        v-else
                        class="faint"
                      >—</span>
                    </td>
                    <td
                      class="num"
                      data-label="Uptime"
                    >
                      {{ fmtUptime(task.startedAt) }}
                    </td>
                    <td
                      class="mono dig"
                      data-label="Digest"
                    >
                      {{ formatDigest(task.imageDigest) }}
                    </td>
                  </tr>
                  <tr v-if="!instances.length">
                    <td
                      colspan="6"
                      class="empty-cell"
                    >
                      {{ t('workloads.detail.noTasks') }}
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </Section>
        </div>

        <!-- Recent activity (col-6) -->
        <div class="col-6">
          <Section :title="t('workloads.detail.sections.activity')">
            <template #icon>
              <History :size="16" />
            </template>
            <div
              v-if="activityEvents.length"
              class="act-mini"
            >
              <div
                v-for="event in activityEvents"
                :key="event.operationId"
                class="am-row"
              >
                <span
                  class="am-dot"
                  :class="eventKind(event.result)"
                  role="img"
                  :title="auditResultLabel(event.result)"
                  :aria-label="auditResultLabel(event.result)"
                />
                <span class="am-t">{{ fmtEventTime(event.startedAt) }}</span>
                <span class="am-action">{{ event.action }}</span>
                <span
                  v-if="event.actor"
                  class="am-detail"
                >{{ event.actor }}</span>
              </div>
            </div>
            <p
              v-else
              class="spec-empty"
            >
              {{ t('workloads.detail.noChanges') }}
            </p>
          </Section>
        </div>

        <!-- Event timeline (col-6) -->
        <div class="col-6">
          <Section :title="t('workloads.detail.sections.timeline')">
            <template #icon>
              <GitCommitHorizontal :size="16" />
            </template>
            <p
              v-if="timelineErrored"
              class="spec-empty"
            >
              {{ t('workloads.detail.timelineError') }}
            </p>
            <div
              v-else-if="timelinePending"
              class="timeline"
              role="status"
            >
              <span class="sr-only">{{ t('workloads.detail.timelineLoading') }}</span>
              <div
                v-for="n in 4"
                :key="n"
                class="tl-row"
                aria-hidden="true"
              >
                <Skeleton class="tl-skel-tm" />
                <Skeleton class="tl-skel-dot" />
                <Skeleton class="tl-skel-tx" />
              </div>
            </div>
            <div
              v-else-if="timelineEntries.length"
              class="timeline"
            >
              <div
                v-for="entry in timelineEntries"
                :key="entry.id"
                class="tl-row"
                :class="entry.kind"
              >
                <span class="tm">{{ fmtEventTime(entry.at) }}</span>
                <span class="dot" />
                <span class="tx">
                  {{ timelineActionLabel(entry.action) }}
                  <template v-if="entry.summary"> · {{ entry.summary }}</template>
                  <template v-if="entry.node"> · {{ entry.node }}</template>
                  <span class="src">{{ timelineSourceLabel(entry.source) }}</span>
                </span>
              </div>
            </div>
            <p
              v-else
              class="spec-empty"
            >
              {{ t('workloads.detail.noTimeline') }}
            </p>
          </Section>
        </div>
      </div>
    </template>
  </div>

  <ConfirmDangerDialog
    :open="showRestartConfirm"
    :title="t('workloads.dialog.restartTitle')"
    :description="t('workloads.dialog.restartDescription', { name: service?.name ?? '' })"
    :confirm-label="t('workloads.dialog.restartConfirm')"
    :what-will-happen="[
      { kind: 'warning', text: t('dialogs.confirm.whatWillHappen.serviceRestart.tasksRecreated') },
      { kind: 'info', text: t('dialogs.confirm.whatWillHappen.serviceRestart.auditRecorded') },
    ]"
    @confirm="confirmRestart"
    @cancel="showRestartConfirm = false"
  />

  <ComposeRefreshDialog
    :open="showComposeRefresh"
    :workload="workload ?? null"
    @confirm="confirmComposeRefresh"
    @cancel="showComposeRefresh = false"
  />

  <DigestRefreshDialog
    :open="showRefreshConfirm"
    :service="service ?? null"
    :node-names="reachableTaskNodeNames"
    @confirm="handleRefreshDigest(false)"
    @cancel="showRefreshConfirm = false"
  />

  <DigestRefreshDialog
    :open="showForceRefreshConfirm"
    :service="service ?? null"
    :node-names="reachableTaskNodeNames"
    force
    @confirm="handleRefreshDigest(true)"
    @cancel="showForceRefreshConfirm = false"
  />

  <ConfirmDangerDialog
    :open="showRemoveConfirm"
    :title="t('workloads.dialog.removeTitle')"
    :description="t('workloads.dialog.removeDescription', { name: service?.name ?? '' })"
    :confirm-label="t('workloads.dialog.removeConfirm')"
    :protected="isProtected"
    :used-by="removeDialogUsedBy"
    :last-seen-used="removeDialogLastSeen"
    :what-will-happen="[
      { kind: 'destructive', text: t('dialogs.confirm.whatWillHappen.serviceRemove.specRemoved') },
      { kind: 'destructive', text: t('dialogs.confirm.whatWillHappen.serviceRemove.tasksTerminated') },
      { kind: 'info', text: t('dialogs.confirm.whatWillHappen.serviceRemove.auditRecorded') },
    ]"
    @confirm="handleRemove"
    @cancel="showRemoveConfirm = false"
  />

  <RuntimeDrawer
    v-if="service"
    :open="showRuntime"
    target-type="service"
    :target-id="service.serviceId"
    :title="service.name"
    :subtitle="service.imageRef"
    :initial-tab="runtimeTab"
    @close="showRuntime = false"
  />

  <RuntimeDrawer
    v-if="instanceRuntime"
    :open="true"
    target-type="container"
    :target-id="instanceRuntime.containerId"
    :title="instanceRuntime.name"
    :initial-tab="instanceRuntime.tab"
    @close="instanceRuntime = null"
  />

  <RuntimeDrawer
    :open="showTaskDrawer"
    target-type="task"
    :target-id="taskDrawerId"
    :title="taskDrawerTitle"
    initial-tab="inspect"
    @close="showTaskDrawer = false"
  />
</template>

<style scoped>
.back-btn {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1);
  font-size: var(--text-sm);
  color: var(--fg-muted);
  background: none;
  border: none;
  padding: 0 0 var(--space-2);
  cursor: pointer;
}

.back-btn:hover {
  color: var(--fg);
}

.title-skel {
  height: 32px;
  width: 240px;
  background: var(--surface-3);
  border-radius: var(--radius-md);
}

/* Mirrors .tl-row's column widths (.tm/.dot/.tx in main.css) so the loading state doesn't
   shift layout once real entries render. */
.tl-skel-tm {
  width: 64px;
  height: 12px;
  flex: none;
}

.tl-skel-dot {
  width: 7px;
  height: 7px;
  margin-top: var(--space-1);
  flex: none;
  border-radius: 50%;
}

.tl-skel-tx {
  height: 14px;
  flex: 1;
}

.skel-page {
  height: 200px;
  background: var(--surface-2);
  border-radius: var(--radius-lg);
}

.wl-substatus {
  display: flex;
  align-items: center;
  gap: var(--space-2-5);
  flex-wrap: wrap;
  font-size: var(--text-sm);
  color: var(--fg-muted);
  margin-top: var(--space-1);
}

.wl-description {
  margin-top: var(--space-1);
  font-size: var(--text-sm);
  color: var(--fg-muted);
  /* The label is free prose an operator wrote, so it wraps rather than being clipped: a
     description cut off mid-sentence is worse than one that costs a line. */
  max-width: 72ch;
}

.sep {
  color: var(--fg-faint);
}

.mono {
  font-family: var(--font-mono);
}

.faint {
  color: var(--fg-faint);
}

.img {
  font-size: var(--text-caption);
  max-width: 240px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.more-glyph {
  font-size: var(--text-xl);
  line-height: 1;
  letter-spacing: var(--space-0-5);
}

.item-danger {
  color: var(--danger-fg);
}

.item-danger:hover {
  background: var(--danger-bg);
}

.section-label {
  font-family: var(--font-cond);
  font-size: var(--text-nano);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  color: var(--fg-faint);
  margin-bottom: var(--space-1);
}

.digest {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
}

.digline {
  display: flex;
  align-items: baseline;
  gap: var(--space-2-5);
}

.digline .tag {
  font-family: var(--font-cond);
  font-size: var(--text-nano);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  color: var(--fg-faint);
  white-space: nowrap;
  min-width: 80px;
}

.digline .hash {
  font-family: var(--font-mono);
  font-size: var(--text-caption);
  color: var(--fg-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.rowhead {
  font-family: var(--font-mono);
  font-size: var(--text-caption);
}

.dig {
  font-family: var(--font-mono);
  font-size: var(--text-caption);
  color: var(--fg-muted);
}

.num {
  text-align: right;
  font-variant-numeric: tabular-nums;
}

.empty-cell {
  color: var(--fg-muted);
  font-size: var(--text-sm);
  text-align: center;
  padding: var(--space-6) var(--space-4) !important;
}
</style>
