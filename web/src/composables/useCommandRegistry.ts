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

import { computed, type Component, type ComputedRef, type Ref } from 'vue'
import { useQuery } from '@tanstack/vue-query'
import { useI18n } from 'vue-i18n'
import {
  LayoutDashboard,
  Boxes,
  Box,
  Server,
  Layers,
  Wrench,
  History,
  Settings,
  Network,
  HardDrive,
  FileCog,
  KeyRound,
  GitCompare,
  ScanSearch,
  Trash2,
  Play,
  Search,
  RefreshCw,
  Activity,
} from '@lucide/vue'
import { serviceKeys, listServices, type Service } from '@/api/services'
import { containerKeys, listContainers, type Container } from '@/api/containers'
import { nodeKeys, listNodes, type Node } from '@/api/nodes'
import { networkKeys, listNetworks, configKeys, listConfigs, secretKeys, listSecrets } from '@/api/swarmResources'
import { volumeKeys, listVolumes } from '@/api/volumes'
import { imageKeys, listImages, type Image } from '@/api/images'
import { auditKeys, listAuditEvents } from '@/api/audit'
import { maintenanceKeys, listJobs, type Job } from '@/api/maintenance'
import { allTargetNodesUnreachable } from '@/lib/maintenanceOutcome'
import { isAgentUnreachable } from './useAgentReachability'
import {
  actionRoute,
  workloadActions,
  containerActions,
  nodeActions,
  type ActionDef,
  type ActionReasonCode,
  type WorkloadActionCtx,
  type ContainerActionCtx,
  type NodeActionCtx,
} from '@/actions/actionDefs'
import { useSession } from './useSession'

export type CommandGroup =
  | 'goto'
  | 'workloads'
  | 'containers'
  | 'nodes'
  | 'resources'
  | 'actions'
  | 'events'
  | 'maintenance'

export interface CommandCandidate {
  id: string
  group: CommandGroup
  label: string
  hint?: string
  keywords?: string[]
  icon: Component
  route?: string
  run?: () => void
  danger?: boolean
  blockedReason?: string
}

type Translate = (key: string, params?: Record<string, unknown>) => string

const RECENT_EVENTS_LIMIT = 10

const JOB_TYPE_ICON = { digest_refresh: GitCompare, scan: ScanSearch, prune: Trash2 } as const

function truthy(value: string | null | undefined): value is string {
  return !!value
}

function itemsOrEmpty<T>(list: { items: T[] } | undefined): T[] {
  return list?.items ?? []
}

const GOTO_ENTRIES: Array<{ id: string; labelKey: string; icon: Component; route: string }> = [
  { id: 'goto-dashboard', labelKey: 'dashboard', icon: LayoutDashboard, route: '/' },
  { id: 'goto-workloads', labelKey: 'workloads', icon: Boxes, route: '/workloads' },
  { id: 'goto-containers', labelKey: 'containers', icon: Box, route: '/containers' },
  { id: 'goto-nodes', labelKey: 'nodes', icon: Server, route: '/nodes' },
  { id: 'goto-resources', labelKey: 'resources', icon: Layers, route: '/resources' },
  { id: 'goto-maintenance', labelKey: 'maintenance', icon: Wrench, route: '/maintenance' },
  { id: 'goto-activity', labelKey: 'activity', icon: History, route: '/activity' },
  { id: 'goto-settings', labelKey: 'settings', icon: Settings, route: '/settings' },
]

function gotoCandidate(entry: (typeof GOTO_ENTRIES)[number], t: Translate): CommandCandidate {
  return {
    id: entry.id,
    group: 'goto',
    // eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys
    label: t(`shell.commandPalette.goto.${entry.labelKey}`),
    icon: entry.icon,
    route: entry.route,
  }
}

function workloadCandidate(svc: Service): CommandCandidate {
  return {
    id: `workload-${svc.serviceId}`,
    group: 'workloads',
    label: svc.name,
    hint: svc.imageRef,
    keywords: [svc.imageDigest, svc.stackName].filter(truthy),
    icon: Box,
    route: `/workloads/${svc.serviceId}`,
  }
}

function containerCandidate(c: { containerId: string; name: string; imageRef: string; composeProject?: string | null; composeService?: string | null; nodeId?: string | null }): CommandCandidate {
  return {
    id: `container-${c.containerId}`,
    group: 'containers',
    label: c.name,
    hint: c.imageRef,
    keywords: [c.composeProject, c.composeService, c.nodeId].filter(truthy),
    icon: Box,
    route: `/containers/${c.containerId}`,
  }
}

function nodeCandidate(n: { nodeId: string; hostname: string; addr?: string | null; role: string; availability: string; status: string }): CommandCandidate {
  return {
    id: `node-${n.nodeId}`,
    group: 'nodes',
    label: n.hostname,
    hint: n.addr ?? n.role,
    keywords: [n.role, n.availability, n.status].filter(truthy),
    icon: Server,
    route: `/nodes/${n.nodeId}`,
  }
}

function networkCandidate(net: { networkId: string; name: string; driver: string }): CommandCandidate {
  return {
    id: `network-${net.networkId}`,
    group: 'resources',
    label: net.name,
    hint: `network · ${net.driver}`,
    icon: Network,
    route: `/resources/networks?q=${encodeURIComponent(net.name)}`,
  }
}

function volumeCandidate(vol: { volumeName: string; driver: string }): CommandCandidate {
  return {
    id: `volume-${vol.volumeName}`,
    group: 'resources',
    label: vol.volumeName,
    hint: `volume · ${vol.driver}`,
    icon: HardDrive,
    route: `/resources/volumes?q=${encodeURIComponent(vol.volumeName)}`,
  }
}

function configCandidate(cfg: { configId: string; name: string }): CommandCandidate {
  return {
    id: `config-${cfg.configId}`,
    group: 'resources',
    label: cfg.name,
    hint: 'config',
    icon: FileCog,
    route: `/resources/configs?q=${encodeURIComponent(cfg.name)}`,
  }
}

function secretCandidate(sec: { secretId: string; name: string }): CommandCandidate {
  return {
    id: `secret-${sec.secretId}`,
    group: 'resources',
    label: sec.name,
    hint: 'secret',
    icon: KeyRound,
    route: `/resources/secrets?q=${encodeURIComponent(sec.name)}`,
  }
}

function imageCandidate(img: Image): CommandCandidate {
  return {
    id: `image-${img.imageRef}`,
    group: 'resources',
    label: img.imageRef,
    hint: img.updateState ?? 'image',
    keywords: [img.runningDigest, img.remoteDigest, img.registry, img.repository].filter(truthy),
    icon: Layers,
    route: `/resources/images?q=${encodeURIComponent(img.imageRef)}`,
  }
}

function eventCandidate(e: { operationId: string; action: string; targetName?: string | null; targetId: string; actor: string; result: string; targetType: string }): CommandCandidate {
  return {
    id: `event-${e.operationId}`,
    group: 'events',
    label: e.action,
    hint: e.targetName ?? e.targetId,
    keywords: [e.actor, e.result, e.targetType].filter(truthy),
    icon: Activity,
    route: '/activity',
  }
}

function jobOpenCandidate(job: Job, t: Translate): CommandCandidate {
  return {
    id: `job-${job.name}`,
    group: 'maintenance',
    label: job.name,
    hint: job.enabled ? job.schedule : `${job.schedule} · ${t('maintenance.row.disabled')}`,
    icon: JOB_TYPE_ICON[job.type],
    route: `/maintenance/${job.name}`,
  }
}

function jobRunCandidate(job: Job, offlineReason: string | undefined, t: Translate): CommandCandidate {
  const base = {
    id: `job-run-${job.name}`,
    group: 'maintenance' as const,
    label: t('shell.commandPalette.maintenanceJob.runNow', { name: job.name }),
    icon: Play,
  }
  return offlineReason
    ? { ...base, blockedReason: offlineReason }
    : { ...base, danger: true, route: `/maintenance/${job.name}?confirm=run` }
}

function jobDryRunCandidate(job: Job, offlineReason: string | undefined, t: Translate): CommandCandidate {
  const base = {
    id: `job-dryrun-${job.name}`,
    group: 'maintenance' as const,
    label: t('shell.commandPalette.maintenanceJob.dryRun', { name: job.name }),
    icon: Search,
  }
  const blockedReason = job.type === 'scan' ? t('maintenance.row.scanDryRunBlocked') : offlineReason
  return blockedReason
    ? { ...base, blockedReason }
    : { ...base, danger: true, route: `/maintenance/${job.name}?confirm=dryrun` }
}

// Job entry + admin-only trigger candidates (gated on `canTrigger`, the caller's isAdmin check).
function jobCandidates(job: Job, offlineReason: string | undefined, canTrigger: boolean, t: Translate): CommandCandidate[] {
  const open = jobOpenCandidate(job, t)
  if (!canTrigger) return [open]
  return [open, jobRunCandidate(job, offlineReason, t), jobDryRunCandidate(job, offlineReason, t)]
}

function refreshOpportunityCandidate(serviceId: string, name: string, img: Image, offlineReason: string | undefined, t: Translate): CommandCandidate {
  const base = {
    id: `refresh-opportunity-${serviceId}-${img.imageRef}`,
    group: 'maintenance' as const,
    label: t('shell.commandPalette.maintenanceJob.refreshOpportunity', { name }),
    hint: img.imageRef,
    icon: RefreshCw,
  }
  return offlineReason
    ? { ...base, blockedReason: offlineReason }
    : { ...base, danger: true, route: `/workloads/${serviceId}?confirm=refresh-digest` }
}

// Translates an ActionDef's reason code into the same copy the action bar would show
// (shell.commandPalette.actionReason.*), keeping the palette's blocked state legible without
// duplicating strings.
function actionReasonText(code: ActionReasonCode | undefined, t: Translate): string | undefined {
  // eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys
  return code ? t(`shell.commandPalette.actionReason.${code}`) : undefined
}

function actionCandidate<TTarget, TCtx>(
  id: string,
  basePath: string,
  name: string,
  def: ActionDef<TTarget, TCtx>,
  target: TTarget,
  ctx: TCtx,
  t: Translate,
): CommandCandidate {
  const reason = actionReasonText(def.blockedReason(target, ctx), t)
  const base = {
    id,
    group: 'actions' as const,
    // eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys
    label: t(`shell.commandPalette.action.${def.labelKey}`, { name }),
    icon: def.icon,
  }
  return reason
    ? { ...base, blockedReason: reason }
    : { ...base, danger: def.danger, route: actionRoute(basePath, def) }
}

// Workload/container action candidates use the same defs (and thus the same blocked-reason
// vocabulary) as WorkloadCard/ContainerCard's own action bars — see actions/actionDefs.ts.
function workloadActionCandidates(svc: Service, ctx: WorkloadActionCtx, t: Translate): CommandCandidate[] {
  return workloadActions.map((def) =>
    actionCandidate(`action-workload-${def.id}-${svc.serviceId}`, `/workloads/${svc.serviceId}`, svc.name, def, { serviceId: svc.serviceId, name: svc.name }, ctx, t),
  )
}

function containerActionCandidates(c: { containerId: string; name: string }, ctx: ContainerActionCtx, t: Translate): CommandCandidate[] {
  return containerActions.map((def) =>
    actionCandidate(`action-container-${def.id}-${c.containerId}`, `/containers/${c.containerId}`, c.name, def, { containerId: c.containerId, name: c.name }, ctx, t),
  )
}

function nodeActionCandidates(n: { nodeId: string; hostname: string }, ctx: NodeActionCtx, t: Translate): CommandCandidate[] {
  return nodeActions.map((def) =>
    actionCandidate(`action-node-${def.id}-${n.nodeId}`, `/nodes/${n.nodeId}`, n.hostname, def, { nodeId: n.nodeId, hostname: n.hostname }, ctx, t),
  )
}

// One candidate per (eligible image, service using it) — a service can appear more than
// once if it shares an update-available image tag with another service.
function refreshOpportunityCandidates(
  images: Image[],
  serviceNames: Map<string, string>,
  offlineReason: string | undefined,
  t: Translate,
): CommandCandidate[] {
  return images
    .filter((img) => img.updateState === 'update-available')
    .flatMap((img) => img.usedByServices.map((serviceId) => ({ serviceId, name: serviceNames.get(serviceId), img })))
    .filter((entry): entry is { serviceId: string; name: string; img: Image } => !!entry.name)
    .map((entry) => refreshOpportunityCandidate(entry.serviceId, entry.name, entry.img, offlineReason, t))
}

// Candidate registry backing the command palette (docs/design_system/features/ui/command-search.md).
// Queries are gated on `active` (palette open) so idle pages never pay these list fetches.
export function useCommandRegistry(active: Ref<boolean>): { candidates: ComputedRef<CommandCandidate[]> } {
  const { t } = useI18n()
  const { isAdmin } = useSession()

  const { data: servicesData } = useQuery({
    queryKey: serviceKeys.list(),
    queryFn: ({ signal }) => listServices({}, signal),
    enabled: active,
  })
  const { data: containersData } = useQuery({
    queryKey: containerKeys.list(),
    queryFn: ({ signal }) => listContainers({}, signal),
    enabled: active,
  })
  const { data: nodesData } = useQuery({
    queryKey: nodeKeys.list(),
    queryFn: ({ signal }) => listNodes({}, signal),
    enabled: active,
  })
  const { data: networksData } = useQuery({
    queryKey: networkKeys.list(),
    queryFn: ({ signal }) => listNetworks(signal),
    enabled: active,
  })
  const { data: volumesData } = useQuery({
    queryKey: volumeKeys.list(),
    queryFn: ({ signal }) => listVolumes({}, signal),
    enabled: active,
  })
  const { data: configsData } = useQuery({
    queryKey: configKeys.list(),
    queryFn: ({ signal }) => listConfigs(signal),
    enabled: active,
  })
  const { data: secretsData } = useQuery({
    queryKey: secretKeys.list(),
    queryFn: ({ signal }) => listSecrets(signal),
    enabled: active,
  })
  const { data: imagesData } = useQuery({
    queryKey: imageKeys.list(),
    queryFn: ({ signal }) => listImages(signal),
    enabled: active,
  })
  const { data: auditData } = useQuery({
    queryKey: auditKeys.list({ limit: RECENT_EVENTS_LIMIT }),
    queryFn: ({ signal }) => listAuditEvents({ limit: RECENT_EVENTS_LIMIT }, signal),
    enabled: active,
  })
  const { data: jobsData } = useQuery({
    queryKey: maintenanceKeys.jobs(),
    queryFn: ({ signal }) => listJobs(signal),
    enabled: active,
  })

  const gotoCandidates = computed<CommandCandidate[]>(() => GOTO_ENTRIES.map((entry) => gotoCandidate(entry, t)))

  const workloadCandidates = computed<CommandCandidate[]>(() => itemsOrEmpty(servicesData.value).map(workloadCandidate))

  const containerCandidates = computed<CommandCandidate[]>(() => itemsOrEmpty(containersData.value).map(containerCandidate))

  const nodeCandidates = computed<CommandCandidate[]>(() => (nodesData.value ?? []).map(nodeCandidate))

  const resourceCandidates = computed<CommandCandidate[]>(() => [
    ...itemsOrEmpty(networksData.value).map(networkCandidate),
    ...itemsOrEmpty(volumesData.value).map(volumeCandidate),
    ...itemsOrEmpty(configsData.value).map(configCandidate),
    ...itemsOrEmpty(secretsData.value).map(secretCandidate),
    ...itemsOrEmpty(imagesData.value).map(imageCandidate),
  ])

  const eventCandidates = computed<CommandCandidate[]>(() => (auditData.value?.events ?? []).map(eventCandidate))

  // All-agents-offline is still the coarse signal for refresh opportunities — those are
  // per-service, not per-job, and don't carry their own target-node list. Job candidates use
  // their own job.targetNodes instead (populated by the backend's ResolveJobTargets), which is
  // narrower: a job whose targets are a subset of nodes blocks independently of unrelated nodes
  // being offline elsewhere.
  const allAgentsOffline = computed(() => {
    const nodes = nodesData.value ?? []
    return nodes.length > 0 && nodes.every((n) => n.agentStatus === 'offline')
  })

  // containerCandidate's own gating (registry has no per-workload task→node mapping, so
  // workload actions reuse the same coarse allAgentsOffline signal as refresh opportunities).
  const agentStatusByNodeId = computed(() => new Map((nodesData.value ?? []).map((n) => [n.nodeId, n.agentStatus])))

  const actionCandidates = computed<CommandCandidate[]>(() => {
    const workloadCtx: WorkloadActionCtx = { isBlocked: allAgentsOffline.value, isAdmin: isAdmin.value }
    const workloadItems = itemsOrEmpty(servicesData.value).flatMap((svc) => workloadActionCandidates(svc, workloadCtx, t))

    const containerItems = itemsOrEmpty(containersData.value).flatMap((c: Container) => {
      const ctx: ContainerActionCtx = {
        isBlocked: isAgentUnreachable(c.nodeId ? agentStatusByNodeId.value.get(c.nodeId) : undefined),
        isAdmin: isAdmin.value,
        isRunning: c.status === 'running',
      }
      return containerActionCandidates({ containerId: c.containerId, name: c.name }, ctx, t)
    })

    const nodeItems = (nodesData.value ?? []).flatMap((n: Node) => {
      const ctx: NodeActionCtx = { isOffline: isAgentUnreachable(n.agentStatus), isAdmin: isAdmin.value }
      return nodeActionCandidates({ nodeId: n.nodeId, hostname: n.hostname }, ctx, t)
    })

    return [...workloadItems, ...containerItems, ...nodeItems]
  })

  const maintenanceCandidates = computed<CommandCandidate[]>(() => {
    const offlineReason = allAgentsOffline.value ? t('shell.commandPalette.maintenanceJob.allAgentsOffline') : undefined
    const jobItems = itemsOrEmpty(jobsData.value).flatMap((job) => {
      const jobOfflineReason = allTargetNodesUnreachable(job.targetNodes)
        ? t('shell.commandPalette.maintenanceJob.allAgentsOffline')
        : undefined
      return jobCandidates(job, jobOfflineReason, isAdmin.value, t)
    })
    if (!isAdmin.value) return jobItems

    const serviceNames = new Map(itemsOrEmpty(servicesData.value).map((s) => [s.serviceId, s.name]))
    const opportunities = refreshOpportunityCandidates(itemsOrEmpty(imagesData.value), serviceNames, offlineReason, t)
    return [...jobItems, ...opportunities]
  })

  const candidates = computed<CommandCandidate[]>(() => [
    ...gotoCandidates.value,
    ...workloadCandidates.value,
    ...containerCandidates.value,
    ...nodeCandidates.value,
    ...resourceCandidates.value,
    ...maintenanceCandidates.value,
    ...eventCandidates.value,
    ...actionCandidates.value,
  ])

  return { candidates }
}
