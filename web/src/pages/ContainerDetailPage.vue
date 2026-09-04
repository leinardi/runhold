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
  Boxes,
  ScrollText,
  SquareTerminal,
  RotateCcw,
  Square,
  FileJson,
  Trash2,
  Copy,
  Activity,
  IdCard,
  GitBranch,
  Server,
  Clock,
  Layers,
  Network,
  HardDrive,
  Terminal,
  Gauge,
  Info,
  Tags,
  History,
} from '@lucide/vue'
import { containerKeys, getContainer, getContainerStats, inspectContainer, listContainers } from '@/api/containers'
import { taskKeys, listTasks } from '@/api/tasks'
import { auditKeys, listAuditEvents } from '@/api/audit'
import { agentKeys, listAgents } from '@/api/agents'
import { nodeKeys, listNodes } from '@/api/nodes'
import { serviceKeys, getService } from '@/api/services'
import { restartContainer, stopContainer, deleteContainer } from '@/api/mutations'
import { errorMessage } from '@/api/client'
import { toStatus } from '@/lib/statusMap'
import { fmtEventTime, eventKind } from '@/lib/eventFormat'
import { formatCpuPercent, formatMemory } from '@/lib/statsFormat'
import { ownerType } from '@/components/detail/ownerType'
import { composeWorkloadId, swarmWorkloadId } from '@/lib/workloadId'
import ActionBtn from '@/components/detail/ActionBtn.vue'
import DetailActionBar from '@/components/detail/DetailActionBar.vue'
import Section from '@/components/detail/Section.vue'
import ReleasePanel from '@/components/detail/ReleasePanel.vue'
import KV from '@/components/detail/KV.vue'
import Signal from '@/components/detail/Signal.vue'
import PortsTable from '@/components/detail/PortsTable.vue'
import NetworksTable from '@/components/detail/NetworksTable.vue'
import MountsTable from '@/components/detail/MountsTable.vue'
import ChipList from '@/components/detail/ChipList.vue'
import LogsSupport from '@/components/detail/LogsSupport.vue'
import SiblingList from '@/components/detail/SiblingList.vue'
import CopyableId from '@/components/detail/CopyableId.vue'
import StatusBadge from '@/components/StatusBadge.vue'
import UpdateBadge from '@/components/UpdateBadge.vue'
import NodeChip from '@/components/NodeChip.vue'
import AgentPill from '@/components/AgentPill.vue'
import ConfirmDangerDialog from '@/components/ConfirmDangerDialog.vue'
import RuntimeDrawer from '@/components/RuntimeDrawer.vue'
import DropdownMenu from '@/components/ui/dropdown-menu/DropdownMenu.vue'
import DropdownMenuTrigger from '@/components/ui/dropdown-menu/DropdownMenuTrigger.vue'
import DropdownMenuContent from '@/components/ui/dropdown-menu/DropdownMenuContent.vue'
import DropdownMenuItem from '@/components/ui/dropdown-menu/DropdownMenuItem.vue'
import DropdownMenuSeparator from '@/components/ui/dropdown-menu/DropdownMenuSeparator.vue'
import { useToast } from '@/composables/useToast'
import { formatRelative } from '@/composables/useTimeFormat'
import {
  inspectEnvNames,
  inspectLogDriver,
  inspectMounts,
  inspectNetworks,
  inspectPath,
  inspectPorts,
} from '@/lib/containerInspect'
import { isAgentUnreachable } from '@/composables/useAgentReachability'
import { useSession } from '@/composables/useSession'
import { useConfirmDeepLink } from '@/composables/useConfirmDeepLink'
import { containerActions, type ContainerActionCtx, type ContainerActionTarget } from '@/actions/actionDefs'
import { useShortcutContext } from '@/composables/useShortcutContext'
import { useAuditResultLabel } from '@/composables/useAuditResultLabel'

const route = useRoute()
const { t } = useI18n()

const auditResultLabel = useAuditResultLabel()
const router = useRouter()
const queryClient = useQueryClient()
const toast = useToast()
const { isAdmin } = useSession()
const { watchQueryAction } = useConfirmDeepLink()

const containerId = computed(() => route.params['containerId'] as string)
const showRestartConfirm = ref(false)
const showStopConfirm = ref(false)
const showRemoveConfirm = ref(false)
const showRuntime = ref(false)
const runtimeTab = ref<'logs' | 'terminal' | 'inspect'>('inspect')
const showTaskDrawer = ref(false)
const taskDrawerId = ref('')
const taskDrawerTitle = ref('')
const actionPending = ref(false)

const { data: container, isPending } = useQuery({
  queryKey: computed(() => containerKeys.detail(containerId.value)),
  queryFn: ({ signal }) => getContainer(containerId.value, signal),
})

const { data: containerInspect } = useQuery({
  queryKey: computed(() => [...containerKeys.detail(containerId.value), 'inspect']),
  queryFn: ({ signal }) => inspectContainer(containerId.value, signal),
})

// Gates the terminal action and the CPU/Mem sampling below. For stats it gates the query and the
// rendered readings alike: disabling a query does not evict its cache, so a container that stops
// mid-visit would otherwise keep showing the last live sample as if it were still burning CPU.
const isRunning = computed(() => container.value?.status === 'running')

// On-demand CPU/Mem (v0.5): the agent samples this container per request, so the reading exists
// only while the page is open. A stopped container is not polled — there is nothing to sample.
const STATS_POLL_MS = 5000
const { data: statsData, isPending: statsPending } = useQuery({
  queryKey: computed(() => containerKeys.stats(containerId.value)),
  queryFn: ({ signal }) => getContainerStats(containerId.value, signal),
  enabled: isRunning,
  refetchInterval: STATS_POLL_MS,
})

// The single gate every stats-derived field reads from: a sample counts as live only while the
// container is running and the first fetch has landed.
const liveStats = computed(() => (isRunning.value && !statsPending.value ? statsData.value : undefined))

const { data: auditData } = useQuery({
  queryKey: computed(() => auditKeys.list({ targetId: containerId.value, limit: 10 })),
  queryFn: ({ signal }) => listAuditEvents({ targetId: containerId.value, limit: 10 }, signal),
})

const { data: agentsData, isPending: agentsPending } = useQuery({
  queryKey: agentKeys.list(),
  queryFn: ({ signal }) => listAgents(signal),
})

const { data: nodesData } = useQuery({
  queryKey: nodeKeys.list(),
  queryFn: ({ signal }) => listNodes({}, signal),
})

const parentServiceId = computed(() => container.value?.serviceId ?? null)

// The parent of a Compose container is a Compose service workload, whose identity is
// (agent, project, service) — the same tuple the workloads projection groups on. Without this the
// ownership signal named the parent and offered no way to reach it, and only Swarm containers had
// a link back at all.
const parentWorkloadId = computed(() => {
  const cont = container.value
  if (!cont) return null

  if (cont.serviceId) return swarmWorkloadId(cont.serviceId)

  if (cont.agentId && cont.composeProject && cont.composeService) {
    return composeWorkloadId(cont.agentId, cont.composeProject, cont.composeService)
  }

  return null
})

const parentWorkloadName = computed(() =>
  parentService.value?.name ?? container.value?.composeService ?? null,
)

// Siblings of a Compose container are the other containers of the same Compose service — the same
// question the parent workload's instances view answers, asked from the instance side.
const composeSiblingParams = computed(() => {
  const cont = container.value

  return cont?.agentId && cont.composeProject && cont.composeService && !cont.serviceId
    ? {
        agentId: cont.agentId,
        composeProject: cont.composeProject,
        composeService: cont.composeService,
      }
    : null
})

const { data: composeSiblingsData } = useQuery({
  queryKey: computed(() => [...containerKeys.all, 'siblings', 'compose', composeSiblingParams.value]),
  queryFn: ({ signal }) => listContainers(composeSiblingParams.value ?? {}, signal),
  enabled: computed(() => !!composeSiblingParams.value),
})

const { data: parentService } = useQuery({
  queryKey: computed(() => parentServiceId.value ? serviceKeys.detail(parentServiceId.value) : ['noop']),
  queryFn: ({ signal }) => parentServiceId.value ? getService(parentServiceId.value, signal) : Promise.resolve(null),
  enabled: computed(() => !!parentServiceId.value),
})

// Namespaced away from containerKeys.list: with no parent the params hash to {}, which is the key
// the dashboard and the containers page fill with the whole container list. A disabled query does
// not fetch but still reads whatever sits under its key, so sharing it would render every container
// in the cluster as this one's siblings.
const { data: siblingsData } = useQuery({
  queryKey: computed(() => [...containerKeys.all, 'siblings', 'service', parentServiceId.value ?? '']),
  queryFn: ({ signal }) => listContainers({ serviceId: parentServiceId.value ?? undefined }, signal),
  enabled: computed(() => !!parentServiceId.value),
})

const { data: tasksData } = useQuery({
  queryKey: computed(() => taskKeys.list({ serviceId: parentServiceId.value ?? undefined })),
  queryFn: ({ signal }) => listTasks({ serviceId: parentServiceId.value ?? undefined }, signal),
  enabled: computed(() => !!parentServiceId.value),
})

const agents = computed(() => agentsData.value ?? [])
const nodes = computed(() => nodesData.value ?? [])
const auditEvents = computed(() => auditData.value?.events ?? [])

const workloadUpdateState = computed(() => parentService.value?.updateState ?? undefined)
const workloadDecision = computed(() => parentService.value?.decision ?? undefined)
const workloadReason = computed(() => parentService.value?.reason ?? undefined)
// Release detection answers per image reference, and a task's reference is its service's — so this
// container's newer-release answer is the parent's, not one of its own.
const workloadRelease = computed(() => parentService.value?.release ?? undefined)
// fallow-ignore-next-line complexity
const hasDigestDrift = computed(() => {
  const cDigest = container.value?.imageDigest
  const sDigest = parentService.value?.imageDigest
  return !!(cDigest && sDigest && cDigest !== sDigest)
})

const containerAgent = computed(() =>
  container.value ? agents.value.find(a => a.agentId === container.value!.agentId) : undefined,
)

// fallow-ignore-next-line complexity
const agentStatus = computed(() => {
  if (agentsPending.value) return 'unknown' as const
  const s = containerAgent.value?.status
  if (s === 'online' || s === 'degraded' || s === 'offline') return s
  return 'unknown' as const
})
const isOffline = computed(() => isAgentUnreachable(agentStatus.value))
const isDegraded = computed(() => agentStatus.value === 'degraded')

const containerNode = computed(() =>
  container.value?.nodeId ? nodes.value.find(n => n.nodeId === container.value!.nodeId) : undefined,
)

const owner = computed(() => container.value ? ownerType(container.value) : 'Standalone')
// runhold.prune.protect is the label the backend enforces (internal/labels). This read used to be
// `runhold.protect`, which matches nothing, so a protected container looked unprotected here and
// the operator only learned otherwise from a 409.
const isProtected = computed(() =>
  container.value?.labels?.['runhold.prune.protect'] === 'true',
)
// Sourced from the shared def like every other action here, so the terminal cannot be offered on
// this page while the palette and the card refuse it.
const terminalActionDef = containerActions.find((def) => def.id === 'terminal')!
const terminalReasonCode = computed(() => terminalActionDef.blockedReason(actionTarget(), actionCtx()))
const terminalDisabled = computed(() => !!terminalReasonCode.value)
const terminalReason = computed(() => {
  if (terminalReasonCode.value === 'controllerUnreachable') {
    return t('containers.detail.actionReason.controllerUnreachable')
  }
  if (terminalReasonCode.value === 'agentOffline') return t('containers.detail.actionReason.agentOffline')
  if (terminalReasonCode.value === 'adminOnly') return t('containers.detail.actionReason.adminOnly')
  return t('containers.detail.actionReason.notRunning')
})

function actionCtx(): ContainerActionCtx {
  return { isBlocked: isOffline.value, isAdmin: isAdmin.value, isRunning: isRunning.value }
}

function actionTarget(): ContainerActionTarget {
  return { containerId: containerId.value, name: container.value?.name ?? '' }
}

// Restart/stop/remove dispatch to admin-only endpoints (server.go's adminRouter group) —
// gating sourced from the shared action def (actions/actionDefs.ts) so the bar and the command
// palette never drift on when a viewer is blocked.
const restartActionDef = containerActions.find((def) => def.id === 'restart')!
const restartReasonCode = computed(() => restartActionDef.blockedReason(actionTarget(), actionCtx()))
const restartBlocked = computed(() => !!restartReasonCode.value || actionPending.value)
const restartReason = computed(() => {
  if (restartReasonCode.value === 'controllerUnreachable') {
    return t('containers.detail.actionReason.controllerUnreachable')
  }
  if (restartReasonCode.value === 'agentOffline') return t('containers.detail.actionReason.agentOffline')
  if (restartReasonCode.value === 'adminOnly') return t('containers.detail.actionReason.adminOnlyAction')
  return undefined
})

const stopActionDef = containerActions.find((def) => def.id === 'stop')!
const stopReasonCode = computed(() => stopActionDef.blockedReason(actionTarget(), actionCtx()))
const stopBlocked = computed(() => !!stopReasonCode.value || actionPending.value)
const stopReason = computed(() => {
  if (stopReasonCode.value === 'controllerUnreachable') {
    return t('containers.detail.actionReason.controllerUnreachable')
  }
  if (stopReasonCode.value === 'agentOffline') return t('containers.detail.actionReason.agentOffline')
  if (stopReasonCode.value === 'adminOnly') return t('containers.detail.actionReason.adminOnlyAction')
  return ''
})

const removeActionDef = containerActions.find((def) => def.id === 'remove')!
const removeReasonCode = computed(() => removeActionDef.blockedReason(actionTarget(), actionCtx()))
// The protect label is deliberately not part of this. Since v0.6 an admin may override it, with an
// audited prune.protect_override event, and the decision belongs in the preflight where they can
// read what they are overriding. A viewer is already blocked by removeReasonCode.
const removeBlocked = computed(() => !!removeReasonCode.value)

// fallow-ignore-next-line complexity
const swarmTask = computed(() =>
  container.value?.taskId
    ? (tasksData.value?.items ?? []).find(t => t.taskId === container.value!.taskId)
    : undefined,
)

// fallow-ignore-next-line complexity
const siblings = computed(() => {
  const c = container.value
  if (!c) return []
  const result: Array<{ id: string; label: string; isCurrent: boolean; hasContainer: boolean }> = []
  // Swarm siblings come from the service's containers, Compose siblings from the project's. Which
  // list to read is decided by the container's own ownership, not by which query is enabled: a
  // disabled query still hands back whatever is cached under its key.
  const peers = composeSiblingParams.value
    ? composeSiblingsData.value?.items ?? []
    : siblingsData.value?.items ?? []
  for (const sibling of peers) {
    result.push({
      id: sibling.containerId,
      label: sibling.name.length > 20 ? sibling.name.slice(0, 20) + '…' : sibling.name,
      isCurrent: sibling.containerId === c.containerId,
      hasContainer: true,
    })
  }
  for (const task of tasksData.value?.items ?? []) {
    if (!task.containerId) {
      const svcName = parentService.value?.name ?? '?'
      result.push({
        id: task.taskId,
        label: `${svcName}.${task.slot ?? '?'}`,
        isCurrent: false,
        hasContainer: false,
      })
    }
  }
  return result
})

// fallow-ignore-next-line complexity
function inspectGet<T>(path: string[]): T | undefined {
  return inspectPath<T>(containerInspect.value, path)
}

const envNames = computed(() => inspectEnvNames(containerInspect.value))

const entrypoint = computed(() => {
  const ep = inspectGet<string | string[]>(['Config', 'Entrypoint'])
  if (!ep) return null
  return Array.isArray(ep) ? ep.join(' ') : ep
})

const command = computed(() => {
  const cmd = inspectGet<string | string[]>(['Config', 'Cmd'])
  if (!cmd) return null
  return Array.isArray(cmd) ? cmd.join(' ') : cmd
})

const workdir = computed(() => inspectGet<string>(['Config', 'WorkingDir']) ?? null)

const logDriver = computed(() => inspectLogDriver(containerInspect.value))

const cpuLimit = computed(() => {
  const quota = inspectGet<number>(['HostConfig', 'CpuQuota'])
  if (!quota || quota <= 0) return null
  const period = inspectGet<number>(['HostConfig', 'CpuPeriod']) ?? 100000
  return `${(quota / period).toFixed(2)} cores`
})

// fallow-ignore-next-line complexity
const memLimit = computed(() => {
  const b = inspectGet<number>(['HostConfig', 'Memory'])
  if (!b || b <= 0) return null
  if (b < 1024 * 1024) return `${b}B`
  if (b < 1024 * 1024 * 1024) return `${(b / 1024 / 1024).toFixed(0)}MB`
  return `${(b / 1024 / 1024 / 1024).toFixed(1)}GB`
})

const mounts = computed(() => inspectMounts(containerInspect.value))

const networks = computed(() => inspectNetworks(containerInspect.value))

const publishedPorts = computed(() => inspectPorts(containerInspect.value))

const repoDigests = computed(() => inspectGet<string[]>(['RepoDigests']) ?? [])

const platform = computed(() => {
  const os = inspectGet<string>(['Os'])
  const arch = inspectGet<string>(['Architecture'])
  if (!os && !arch) return null
  return [os, arch].filter(Boolean).join('/')
})

function fmtDate(d: string | null | undefined): string {
  if (!d) return '—'
  return new Date(d).toLocaleString()
}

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

const ownerSignal = computed(() => {
  const o = owner.value
  if (o === 'Swarm') {
    return { variant: 'warn' as const, title: t('containers.detail.ownership.swarm.title'), body: t('containers.detail.ownership.swarm.body') }
  }
  if (o === 'Compose') {
    return { variant: 'info' as const, title: t('containers.detail.ownership.compose.title'), body: t('containers.detail.ownership.compose.body') }
  }
  return { variant: 'info' as const, title: t('containers.detail.ownership.standalone.title'), body: t('containers.detail.ownership.standalone.body') }
})

// fallow-ignore-next-line complexity
const signals = computed(() => {
  const c = container.value
  if (!c) return []
  const result: Array<{ variant: 'danger' | 'warn' | 'info' | 'ok'; title: string; body: string; actionType?: 'node' }> = []
  if (isOffline.value) {
    result.push({ variant: 'warn', title: t('containers.detail.signals.agentOffline.title'), body: t('containers.detail.signals.agentOffline.body', { node: containerNode.value?.hostname ?? c.nodeId ?? '?' }), actionType: 'node' })
  } else if (isDegraded.value) {
    result.push({ variant: 'warn', title: t('containers.detail.signals.agentDegraded.title'), body: t('containers.detail.signals.agentDegraded.body', { node: containerNode.value?.hostname ?? c.nodeId ?? '?' }) })
  }
  const status = c.status
  if (status === 'failed') {
    result.push({ variant: 'danger', title: t('containers.detail.signals.failed.title'), body: t('containers.detail.signals.failed.body', { code: swarmTask.value?.exitCode ?? '?' }) })
  } else if (status === 'exited') {
    result.push({ variant: 'danger', title: t('containers.detail.signals.exited.title'), body: t('containers.detail.signals.exited.body', { code: swarmTask.value?.exitCode ?? '?' }) })
  } else if (status === 'starting' || status === 'created') {
    result.push({ variant: 'info', title: t('containers.detail.signals.starting.title'), body: t('containers.detail.signals.starting.body') })
  }
  const desired = swarmTask.value?.desiredState
  if (desired && desired !== c.status && !(c.status === 'running' && desired === 'running')) {
    result.push({ variant: 'info', title: t('containers.detail.signals.desiredMismatch.title'), body: t('containers.detail.signals.desiredMismatch.body', { current: c.status, desired }) })
  }
  if (logDriver.value && !['json-file', 'journald', 'local', ''].includes(logDriver.value)) {
    result.push({ variant: 'warn', title: t('containers.detail.signals.unsupportedLogDriver.title'), body: t('containers.detail.signals.unsupportedLogDriver.body', { driver: logDriver.value }) })
  }
  return result
})

// fallow-ignore-next-line complexity
async function handleRestart() {
  actionPending.value = true
  try {
    await restartContainer(containerId.value)
    toast.success(t('toast.container.restartStarted', { name: container.value?.name ?? containerId.value }), {
      actionLabel: t('common.action.viewInActivity'),
      actionTo: '/activity',
    })
    void queryClient.invalidateQueries({ queryKey: containerKeys.detail(containerId.value) })
  } catch (err) {
    toast.error(errorMessage(err, t('toast.container.restartError', { name: container.value?.name ?? containerId.value })))
  } finally {
    actionPending.value = false
  }
}

// fallow-ignore-next-line complexity
async function handleStop() {
  showStopConfirm.value = false
  actionPending.value = true
  try {
    await stopContainer(containerId.value)
    toast.success(t('toast.container.stopSuccess', { name: container.value?.name ?? containerId.value }))
    void queryClient.invalidateQueries({ queryKey: containerKeys.detail(containerId.value) })
  } catch (err) {
    toast.error(errorMessage(err, t('toast.container.stopError', { name: container.value?.name ?? containerId.value })))
  } finally {
    actionPending.value = false
  }
}

// fallow-ignore-next-line complexity
async function handleRemove(override: boolean) {
  showRemoveConfirm.value = false
  actionPending.value = true
  try {
    await deleteContainer(containerId.value, override)
    toast.success(t('toast.container.removeSuccess', { name: container.value?.name ?? containerId.value }))
    void queryClient.invalidateQueries({ queryKey: containerKeys.all })
    await router.push('/containers')
  } catch (err) {
    toast.error(errorMessage(err, t('toast.container.removeError', { name: container.value?.name ?? containerId.value })))
  } finally {
    actionPending.value = false
  }
}

function openRuntime(tab: 'logs' | 'terminal' | 'inspect') {
  runtimeTab.value = tab
  showRuntime.value = true
}

// The letter shortcuts for this container (docs/features/ui/keyboard-shortcuts.md). Bound rather
// than registered once: an action that is blocked — agent offline, viewer role, a stopped container
// — is left out entirely, and that changes while the page is open.
//
// R and X open their confirmation rather than dispatching. A keystroke is easy to fire by accident,
// and these restart and delete things; the deep-link path already treats a non-pointer trigger this
// way (command-search.md), and a shortcut is the same kind of trigger. There is no letter for Stop:
// keyboard-shortcuts.md defines six, and none of them is stop.
useShortcutContext().bindActions(() => ({
  entityType: 'container',
  defs: containerActions,
  actions: {
    ...(isOffline.value ? {} : { L: () => openRuntime('logs') }),
    ...(terminalDisabled.value ? {} : { T: () => openRuntime('terminal') }),
    I: () => openRuntime('inspect'),
    ...(restartBlocked.value ? {} : { R: () => { showRestartConfirm.value = true } }),
    ...(removeBlocked.value ? {} : { X: () => { showRemoveConfirm.value = true } }),
  },
}))

async function confirmRestart() {
  showRestartConfirm.value = false
  await handleRestart()
}

type ConfirmAction = 'restart' | 'stop' | 'remove'

function parseConfirmAction(raw: string): ConfirmAction | null {
  if (raw === 'restart' || raw === 'stop' || raw === 'remove') return raw
  return null
}

// Command palette / notifier deep links (?confirm=…) — open the same confirmation surface as
// the action bar buttons, never execute directly (command-search.md). Every confirm action on
// this page (restart/stop/remove) dispatches to an admin-only endpoint (server.go's adminRouter
// group), so the whole watch is gated on isAdmin — a pasted/bookmarked link must not open a
// confirmation a viewer's Confirm click would just 403 on.
watchQueryAction('confirm', parseConfirmAction, () => !!container.value && isAdmin.value, (action) => {
  if (action === 'restart' && !isOffline.value) showRestartConfirm.value = true
  if (action === 'stop' && !isOffline.value && isRunning.value) showStopConfirm.value = true
  if (action === 'remove') showRemoveConfirm.value = true
})

type RuntimeParam = 'logs' | 'terminal' | 'inspect'

function parseRuntimeParam(raw: string): RuntimeParam | null {
  if (raw === 'logs' || raw === 'terminal' || raw === 'inspect') return raw
  return null
}

// Command palette deep link (?runtime=…) — opens the same drawer tab the action bar buttons open.
watchQueryAction('runtime', parseRuntimeParam, () => !!container.value, (tab) => {
  if (tab === 'terminal' && terminalDisabled.value) return
  if (tab === 'logs' && isOffline.value) return
  openRuntime(tab)
})

async function handleCopyId() {
  if (!container.value) return
  await navigator.clipboard.writeText(container.value.containerId)
  toast.success(t('detail.copied'))
}

function handleIdCopied() {
  toast.success(t('detail.copied'))
}

interface KVRow {
  k: string
  v?: string | null
  mono?: boolean
}

// fallow-ignore-next-line complexity
const ownershipRows = computed((): KVRow[] => {
  const rows: KVRow[] = [{ k: t('containers.detail.fields.owner'), v: owner.value }]
  const o = owner.value
  const ps = parentService.value
  const st = swarmTask.value
  const c = container.value
  if (o === 'Swarm' && ps) rows.push({ k: t('containers.detail.fields.parentWorkload'), v: ps.name })
  if (o === 'Swarm' && st?.taskId) rows.push({ k: t('containers.detail.fields.taskId'), v: st.taskId, mono: true })
  if (o === 'Swarm' && st?.slot != null) rows.push({ k: t('containers.detail.fields.slot'), v: String(st.slot), mono: true })
  if (o === 'Compose' && c?.composeProject) rows.push({ k: t('containers.detail.fields.composeProject'), v: c.composeProject, mono: true })
  if (o === 'Compose' && c?.composeService) rows.push({ k: t('containers.detail.fields.composeService'), v: c.composeService, mono: true })
  return rows
})

// A stopped container reads "—" without ever making a request.
const cpuText = computed(() => formatCpuPercent(liveStats.value?.cpuPercent))
const memText = computed(() => formatMemory(liveStats.value?.memoryBytes, liveStats.value?.memoryLimitBytes))

// Explains an em dash on a container that is running: the agent reached the engine but could not
// sample it. A stopped container needs no note — the state badge above already says why.
const statsNote = computed(() => (liveStats.value?.error ? t('containers.detail.stats.unavailable') : null))

// fallow-ignore-next-line complexity
const runtimeRows = computed((): KVRow[] => {
  const c = container.value
  if (!c) return []
  const rows: KVRow[] = [
    { k: t('containers.detail.fields.status'), v: c.status },
    { k: t('containers.detail.fields.health'), v: c.healthStatus ?? null },
    { k: t('containers.detail.fields.restarts'), v: String(c.restartCount), mono: true },
  ]
  const st = swarmTask.value
  if (owner.value === 'Swarm' && st) rows.push({ k: t('containers.detail.fields.desiredState'), v: st.desiredState, mono: true })
  if (st?.exitCode != null) rows.push({ k: t('containers.detail.fields.exitCode'), v: String(st.exitCode), mono: true })
  if (st?.error) rows.push({ k: t('containers.detail.fields.taskError'), v: st.error })
  rows.push(
    { k: t('containers.detail.fields.cpuPct'), v: cpuText.value, mono: true },
    { k: t('containers.detail.fields.memUsage'), v: memText.value, mono: true },
  )
  return rows
})
</script>

<template>
  <div class="detail-page">
    <!-- Sticky identity + action band -->
    <div class="detail-band">
      <div class="crumbs">
        <button
          class="btn ghost sm"
          @click="router.push('/containers')"
        >
          <ChevronLeft :size="15" />
          {{ t('containers.detail.back') }}
        </button>
        <template v-if="parentService">
          <span class="crumb-sep">/</span>
          <button
            class="btn ghost sm crumb-parent"
            @click="router.push({ name: 'workload-detail', params: { workloadId: parentService.serviceId } })"
          >
            <Boxes :size="14" />
            {{ parentService.name }}
          </button>
        </template>
      </div>

      <div
        v-if="container"
        class="detail-head"
      >
        <div class="dh-main">
          <h1 class="mono ctr-title">
            {{ container.name }}
            <span class="typechip lg">{{ owner }} {{ owner === 'Swarm' ? t('containers.detail.ownerLabel.task') : t('containers.detail.ownerLabel.container') }}</span>
          </h1>
          <div class="wl-substatus">
            <StatusBadge :status="toStatus(container.status)" />
            <span
              v-if="container.healthStatus"
              class="health-pill"
              :class="container.healthStatus === 'healthy' ? 'ok' : container.healthStatus === 'starting' ? 'info' : 'warn'"
            >
              {{ container.healthStatus }}
            </span>
            <span class="sep">·</span>
            <CopyableId
              :value="container.containerId"
              :short="true"
              @copied="handleIdCopied"
            />
            <span class="sep">·</span>
            <NodeChip
              v-if="container.nodeId"
              :node-id="container.nodeId"
            />
            <AgentPill :status="agentStatus" />
          </div>
        </div>

        <DetailActionBar :label="t('containers.detail.actionsAriaLabel', { name: container.name })">
          <!-- Repeated as the action the mobile bar keeps visible: reading logs changes nothing,
               which is the property a button pinned above the thumb needs. -->
          <template #primary>
            <ActionBtn
              :icon="ScrollText"
              :label="t('containers.detail.action.logs')"
              :disabled="isOffline"
              :reason="t('containers.detail.actionReason.agentOffline')"
              @click="openRuntime('logs')"
            />
          </template>

          <span class="detail-actionbar__wide-copy">
            <ActionBtn
              :icon="ScrollText"
              :label="t('containers.detail.action.logs')"
              :disabled="isOffline"
              :reason="t('containers.detail.actionReason.agentOffline')"
              @click="openRuntime('logs')"
            />
          </span>
          <ActionBtn
            :icon="SquareTerminal"
            :label="t('containers.detail.action.terminal')"
            :disabled="terminalDisabled"
            :reason="terminalReason"
            @click="openRuntime('terminal')"
          />
          <ActionBtn
            :icon="RotateCcw"
            :label="t('containers.detail.action.restart')"
            :disabled="restartBlocked"
            :reason="restartReason"
            @click="handleRestart"
          />
          <ActionBtn
            :icon="Square"
            :label="t('containers.detail.action.stop')"
            :disabled="stopBlocked"
            :reason="stopReason"
            @click="showStopConfirm = true"
          />
          <ActionBtn
            :icon="FileJson"
            :label="t('containers.detail.action.inspect')"
            @click="openRuntime('inspect')"
          />
          <DropdownMenu>
            <DropdownMenuTrigger as-child>
              <button
                class="btn secondary icon"
                :aria-label="t('containers.detail.action.moreActions')"
              >
                <!-- eslint-disable-next-line @intlify/vue-i18n/no-raw-text -->
                <span class="more-glyph">···</span>
              </button>
            </DropdownMenuTrigger>
            <DropdownMenuContent>
              <DropdownMenuItem @click="handleCopyId">
                <Copy :size="15" />
                {{ t('containers.detail.action.copyId') }}
              </DropdownMenuItem>
              <DropdownMenuItem
                v-if="parentService"
                @click="router.push({ name: 'workload-detail', params: { workloadId: parentService.serviceId } })"
              >
                <Boxes :size="15" />
                {{ t('containers.detail.action.openWorkload') }}
              </DropdownMenuItem>
              <DropdownMenuItem
                v-if="container.nodeId"
                @click="router.push({ name: 'node-detail', params: { nodeId: container.nodeId } })"
              >
                <Server :size="15" />
                {{ t('containers.detail.action.openNode') }}
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem
                class="item-danger"
                :disabled="removeBlocked"
                @click="showRemoveConfirm = true"
              >
                <Trash2 :size="15" />
                {{ t('containers.detail.action.remove') }}
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </DetailActionBar>
      </div>

      <div
        v-else-if="isPending"
        class="title-skel"
      />
    </div>

    <div
      v-if="isPending"
      class="skel-page"
    />

    <template v-else-if="container">
      <!-- Ownership signal (always-on) + state signals -->
      <div class="signal-stack">
        <Signal
          :variant="ownerSignal.variant"
          :title="ownerSignal.title"
        >
          {{ ownerSignal.body }}
          <template
            v-if="parentWorkloadId && parentWorkloadName"
            #action
          >
            <ActionBtn
              :icon="Boxes"
              :label="parentWorkloadName"
              @click="router.push({ name: 'workload-detail', params: { workloadId: parentWorkloadId } })"
            />
          </template>
        </Signal>
        <Signal
          v-for="(sig, i) in signals"
          :key="i"
          :variant="sig.variant"
          :title="sig.title"
        >
          {{ sig.body }}
          <template
            v-if="sig.actionType === 'node' && container.nodeId"
            #action
          >
            <ActionBtn
              :icon="Server"
              :label="t('containers.detail.action.openNode')"
              @click="router.push({ name: 'node-detail', params: { nodeId: container.nodeId } })"
            />
          </template>
        </Signal>
      </div>

      <!-- 12-column section grid -->
      <div class="wd-grid">
        <!-- Identity (col-4) -->
        <div class="col-4">
          <Section :title="t('containers.detail.sections.identity')">
            <template #icon>
              <IdCard :size="16" />
            </template>
            <KV
              :rows="[
                { k: t('containers.detail.fields.shortId'), v: container.containerId.slice(0, 12), mono: true },
                { k: t('containers.detail.fields.fullId'), v: container.containerId, mono: true },
              ]"
            />
          </Section>
        </div>

        <!-- Ownership / source (col-4) -->
        <div class="col-4">
          <Section :title="t('containers.detail.sections.ownership')">
            <template #icon>
              <GitBranch :size="16" />
            </template>
            <KV :rows="ownershipRows" />
          </Section>
        </div>

        <!-- Node context (col-4) -->
        <div class="col-4">
          <Section :title="t('containers.detail.sections.node')">
            <template #icon>
              <Server :size="16" />
            </template>
            <KV
              :rows="[
                { k: t('containers.detail.fields.node'), v: containerNode?.hostname ?? container.nodeId ?? '—' },
                { k: t('containers.detail.fields.agent'), v: agentStatus },
                { k: t('containers.detail.fields.lastContact'), v: containerAgent?.lastSeenAt ? new Date(containerAgent.lastSeenAt).toLocaleString() : '—', mono: true },
                { k: t('containers.detail.fields.engine'), v: containerNode?.engineVersion ?? containerAgent?.engineVersion ?? null, mono: true },
              ]"
            />
          </Section>
        </div>

        <!-- Runtime status (col-6) -->
        <div class="col-6">
          <Section :title="t('containers.detail.sections.runtime')">
            <template #icon>
              <Activity :size="16" />
            </template>
            <KV :rows="runtimeRows" />
            <div
              v-if="statsNote"
              class="spec-note"
            >
              <Info :size="13" />
              <span>{{ statsNote }}</span>
            </div>
          </Section>
        </div>

        <!-- Timing (col-6) -->
        <div class="col-6">
          <Section :title="t('containers.detail.sections.timing')">
            <template #icon>
              <Clock :size="16" />
            </template>
            <KV
              :rows="[
                { k: t('containers.detail.fields.created'), v: fmtDate(container.createdAt), mono: true },
                { k: t('containers.detail.fields.started'), v: fmtDate(container.startedAt), mono: true },
                container.startedAt && !swarmTask?.finishedAt
                  ? { k: t('containers.detail.fields.uptime'), v: fmtUptime(container.startedAt), mono: true }
                  : { k: t('containers.detail.fields.finished'), v: fmtDate(swarmTask?.finishedAt), mono: true },
              ]"
            />
          </Section>
        </div>

        <!-- Image (col-6) -->
        <div class="col-6">
          <Section :title="t('containers.detail.sections.image')">
            <template #icon>
              <Layers :size="16" />
            </template>
            <template
              v-if="workloadUpdateState || hasDigestDrift"
              #right
            >
              <UpdateBadge
                v-if="workloadUpdateState"
                :update-status="workloadUpdateState"
                :decision="workloadDecision"
                :reason="workloadReason"
                :from="workloadRelease?.runningTag"
                :to="workloadRelease?.latestMajor"
              />
              <span
                v-if="hasDigestDrift"
                class="update-badge update--warn"
                :title="t('containers.detail.fields.digestDrift')"
              >{{ t('badges.condition.imageDrift.label') }}</span>
            </template>
            <KV
              :rows="[
                { k: t('containers.detail.fields.image'), v: container.imageRef, mono: true },
                { k: t('containers.detail.fields.imageId'), v: container.imageId?.slice(0, 20) ?? null, mono: true },
                { k: t('containers.detail.fields.platform'), v: platform, mono: true },
              ]"
            />
            <ReleasePanel :release="workloadRelease" />
            <div
              v-if="repoDigests.length"
              class="digest-list"
            >
              <div class="section-label">
                {{ t('containers.detail.fields.repoDigests') }}
              </div>
              <div class="chiplist">
                <span
                  v-for="d in repoDigests"
                  :key="d"
                  class="speckip"
                >
                  <span class="ck mono">{{ d.slice(0, 40) }}…</span>
                </span>
              </div>
            </div>
          </Section>
        </div>

        <!-- Network (col-6) -->
        <div class="col-6">
          <Section :title="t('containers.detail.sections.network')">
            <template #icon>
              <Network :size="16" />
            </template>
            <div class="section-label">
              {{ t('detail.networks.name') }}
            </div>
            <NetworksTable :networks="networks" />
            <div class="section-label section-label--gap">
              {{ t('detail.ports.published') }}
            </div>
            <PortsTable :ports="publishedPorts" />
          </Section>
        </div>

        <!-- Storage (col-6) -->
        <div class="col-6">
          <Section :title="t('containers.detail.sections.storage')">
            <template #icon>
              <HardDrive :size="16" />
            </template>
            <MountsTable :mounts="mounts" />
          </Section>
        </div>

        <!-- Process (col-6) -->
        <div class="col-6">
          <Section :title="t('containers.detail.sections.process')">
            <template #icon>
              <Terminal :size="16" />
            </template>
            <KV
              :rows="[
                { k: t('containers.detail.fields.entrypoint'), v: entrypoint, mono: true },
                { k: t('containers.detail.fields.command'), v: command, mono: true },
                { k: t('containers.detail.fields.workdir'), v: workdir, mono: true },
              ]"
            />
          </Section>
        </div>

        <!-- Resource limits (col-4) -->
        <div class="col-4">
          <Section :title="t('containers.detail.sections.limits')">
            <template #icon>
              <Gauge :size="16" />
            </template>
            <KV
              :rows="[
                { k: t('containers.detail.fields.cpuLimit'), v: cpuLimit, mono: true },
                { k: t('containers.detail.fields.memLimit'), v: memLimit, mono: true },
              ]"
            />
          </Section>
        </div>

        <!-- Logs support (col-4) -->
        <div class="col-4">
          <Section :title="t('containers.detail.sections.logs')">
            <template #icon>
              <ScrollText :size="16" />
            </template>
            <LogsSupport
              :driver="logDriver"
              :blocked="isOffline"
              @open-logs="openRuntime('logs')"
            />
          </Section>
        </div>

        <!-- Sibling instances (col-4) -->
        <div class="col-4">
          <Section
            :title="t('containers.detail.sections.siblings')"
            :count="siblings.length"
          >
            <template #icon>
              <Copy :size="16" />
            </template>
            <SiblingList
              :siblings="siblings"
              @open-container="id => router.push({ name: 'container-detail', params: { containerId: id } })"
              @open-task="id => { taskDrawerId = id; taskDrawerTitle = id; showTaskDrawer = true }"
            />
          </Section>
        </div>

        <!-- Metadata (col-6) -->
        <div class="col-6">
          <Section :title="t('containers.detail.sections.metadata')">
            <template #icon>
              <Tags :size="16" />
            </template>
            <div class="section-label">
              {{ t('containers.detail.fields.labels') }}
            </div>
            <ChipList
              :items="container.labels ?? {}"
              kind="label"
              :empty="t('detail.empty.noLabels')"
            />
            <div class="section-label section-label--gap">
              {{ t('containers.detail.fields.envVars') }}
              <span class="faint">{{ t('containers.detail.fields.envRedacted') }}</span>
            </div>
            <ChipList
              :items="envNames"
              kind="env"
              :redacted="true"
              :empty="t('detail.empty.noEnv')"
            />
          </Section>
        </div>

        <!-- Recent activity (col-6) -->
        <div class="col-6">
          <Section :title="t('containers.detail.sections.activity')">
            <template #icon>
              <History :size="16" />
            </template>
            <div
              v-if="auditEvents.length"
              class="act-mini"
            >
              <div
                v-for="event in auditEvents"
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
              </div>
            </div>
            <p
              v-else
              class="spec-empty"
            >
              {{ t('containers.detail.noActivity') }}
            </p>
          </Section>
        </div>
      </div>
    </template>
  </div>

  <ConfirmDangerDialog
    :open="showRestartConfirm"
    :title="t('containers.dialog.restartTitle')"
    :description="t('containers.dialog.restartDescription', { name: container?.name ?? '' })"
    :confirm-label="t('containers.dialog.restartConfirm')"
    :protected="false"
    :what-will-happen="[
      { kind: 'warning', text: t('dialogs.confirm.whatWillHappen.containerRestart.processRestarted') },
      { kind: 'info', text: t('dialogs.confirm.whatWillHappen.containerRestart.auditRecorded') },
    ]"
    @confirm="confirmRestart"
    @cancel="showRestartConfirm = false"
  />

  <ConfirmDangerDialog
    :open="showStopConfirm"
    :title="t('containers.dialog.stopTitle')"
    :description="t('containers.dialog.stopDescription', { name: container?.name ?? '' })"
    :confirm-label="t('containers.dialog.stopConfirm')"
    :protected="false"
    :used-by="parentService ? [{ id: parentService.serviceId, label: parentService.name, href: `/workloads/${parentService.serviceId}` }] : null"
    :last-seen-used="container?.startedAt ? { timestamp: container.startedAt, relative: formatRelative(container.startedAt) } : null"
    :what-will-happen="[
      { kind: 'warning', text: t('dialogs.confirm.whatWillHappen.containerStop.processStopped') },
      { kind: 'info', text: t('dialogs.confirm.whatWillHappen.containerStop.auditRecorded') },
    ]"
    @confirm="handleStop"
    @cancel="showStopConfirm = false"
  />

  <ConfirmDangerDialog
    :open="showRemoveConfirm"
    :title="t('containers.dialog.removeTitle')"
    :description="t('containers.dialog.removeDescription', { name: container?.name ?? '' })"
    :confirm-label="t('containers.dialog.removeConfirm')"
    :protected="isProtected"
    :opt-in-label="isProtected && isAdmin ? t('dialogs.confirm.removal.overrideLabel') : undefined"
    :opt-in-description="isProtected && isAdmin ? t('dialogs.confirm.removal.overrideDescription') : undefined"
    :used-by="parentService ? [{ id: parentService.serviceId, label: parentService.name, href: `/workloads/${parentService.serviceId}` }] : null"
    :last-seen-used="container?.startedAt ? { timestamp: container.startedAt, relative: formatRelative(container.startedAt) } : null"
    :what-will-happen="[
      { kind: 'destructive', text: t('dialogs.confirm.whatWillHappen.containerRemove.containerRemoved') },
      { kind: 'info', text: t('dialogs.confirm.whatWillHappen.containerRemove.auditRecorded') },
    ]"
    @confirm="handleRemove"
    @cancel="showRemoveConfirm = false"
  />

  <RuntimeDrawer
    v-if="container"
    :open="showRuntime"
    target-type="container"
    :target-id="container.containerId"
    :title="container.name"
    :subtitle="container.imageRef"
    :initial-tab="runtimeTab"
    @close="showRuntime = false"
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
.title-skel {
  height: 32px;
  width: 240px;
  background: var(--surface-3);
  border-radius: var(--radius-md);
}

.skel-page {
  height: 200px;
  background: var(--surface-2);
  border-radius: var(--radius-lg);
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

.section-label--gap {
  margin-top: var(--space-3);
}

.digest-list {
  margin-top: var(--space-3);
}

.chiplist {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-1-5);
  margin-top: var(--space-1-5);
}

.typechip {
  display: inline-flex;
  align-items: center;
  height: 20px;
  padding: 0 var(--space-2);
  border-radius: var(--radius-full);
  font-family: var(--font-cond);
  font-size: var(--text-nano);
  font-weight: var(--weight-semibold);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  background: var(--surface-3);
  border: 1px solid var(--border-default);
  color: var(--fg-muted);
}

.typechip.lg {
  font-size: var(--text-micro);
  height: 22px;
}

.act-mini {
  display: flex;
  flex-direction: column;
}
</style>
