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
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useQuery } from '@tanstack/vue-query'
import { Activity, IdCard, RefreshCw, ScrollText } from '@lucide/vue'
import {
  getServiceStats,
  inspectService,
  listServiceRefreshHistory,
  listServiceTimeline,
  serviceKeys,
  type Service,
} from '@/api/services'
import { agentReadKeys } from '@/api/agentReads'
import { auditKeys, listAuditEvents } from '@/api/audit'
import { listTasks, taskKeys, type Task } from '@/api/tasks'
import { listNodes, nodeKeys } from '@/api/nodes'
import { listNetworks, networkKeys } from '@/api/swarmResources'
import type { Workload } from '@/api/workloads'
import {
  serviceConfigNames,
  serviceConstraints,
  serviceEnvNames,
  serviceLogDriver,
  serviceLogReadable,
  serviceMounts,
  serviceNetworks,
  servicePorts,
  serviceSecretNames,
} from '@/lib/containerInspect'
import { formatCpuPercent, formatMemoryBinary, NO_VALUE } from '@/lib/statsFormat'
import { formatDateTime } from '@/composables/useTimeFormat'
import { hostnamesOf } from '@/composables/useNodeNames'
import Section from '@/components/detail/Section.vue'
import KV from '@/components/detail/KV.vue'
import CopyableId from '@/components/detail/CopyableId.vue'
import SignalStack from '@/components/detail/SignalStack.vue'
import type { ActionState } from '@/composables/useWorkloadActionReasons'
import LogsSupport from '@/components/detail/LogsSupport.vue'
import ImageUpdateSection from '@/components/detail/ImageUpdateSection.vue'
import PlacementSection from '@/components/detail/PlacementSection.vue'
import RuntimeResourcesSection from '@/components/detail/RuntimeResourcesSection.vue'
import ConfigurationSection from '@/components/detail/ConfigurationSection.vue'
import TaskInstancesSection from '@/components/detail/TaskInstancesSection.vue'
import ActivitySection from '@/components/detail/ActivitySection.vue'
import TimelineSection from '@/components/detail/TimelineSection.vue'
import ForensicsPanel from '@/components/ForensicsPanel.vue'
import { swarmSignals } from './workloadSignals'
import { isRolloutMoving } from '@/lib/workloadStatus'
import { placementReplicasLabel } from '@/lib/workloadReplicas'
import { joinSentences } from '@/lib/punctuation'
import RefreshHistoryTable from '@/components/RefreshHistoryTable.vue'

const props = defineProps<{
  service: Service
  workload: Workload
  /** Every runtime action is unavailable, for one of the two reasons the next two props tell apart. */
  blocked: boolean
  /** The backend said the agent is offline, rather than a query failing to say either way. */
  confirmedOffline: boolean
  /** A tasks or nodes query failed, so reachability is unknown rather than known-bad. */
  reachabilityUnknown: boolean
  /** The action bar's Refresh digest gate, which the Image & update card's button shares. */
  refresh: ActionState
}>()

const emit = defineEmits<{
  openLogs: []
  openTask: [task: Task]
  refresh: []
}>()

const { t } = useI18n()

const serviceId = computed(() => props.service.serviceId)

// The Swarm-only reads. They go through the same query keys the page's own reachability queries
// use, so tasks and nodes are one cache entry shared with it rather than a second fetch.
const { data: serviceInspect } = useQuery({
  queryKey: computed(() => agentReadKeys.inspectService(serviceId.value)),
  queryFn: ({ signal }) => inspectService(serviceId.value, signal),
})

const { data: tasksData } = useQuery({
  queryKey: computed(() => taskKeys.list({ serviceId: serviceId.value })),
  queryFn: ({ signal }) => listTasks({ serviceId: serviceId.value, limit: 50 }, signal),
})

const { data: nodesData } = useQuery({
  queryKey: nodeKeys.list(),
  queryFn: ({ signal }) => listNodes({}, signal),
})

// Audit events — "Recent activity" only; the event timeline has its own merged endpoint.
const { data: auditData } = useQuery({
  queryKey: computed(() => auditKeys.list({ targetId: serviceId.value, limit: 20 })),
  queryFn: ({ signal }) => listAuditEvents({ targetId: serviceId.value, limit: 20 }, signal),
})

// Combined event timeline: audit + task transitions + Docker events + Swarm rollout milestones.
const { data: timelineData, isPending: timelinePending, isError: timelineErrored } = useQuery({
  queryKey: computed(() => serviceKeys.timeline(serviceId.value)),
  queryFn: ({ signal }) => listServiceTimeline(serviceId.value, signal),
})

const { data: refreshHistoryData } = useQuery({
  queryKey: computed(() => serviceKeys.refreshHistory(serviceId.value)),
  queryFn: ({ signal }) => listServiceRefreshHistory(serviceId.value, signal),
})

// On-demand CPU/Mem (v0.5): the agents sample the running replicas per request, so this exists only
// while the page is open. refetchIntervalInBackground stays off by default, which is what keeps a
// backgrounded tab from sampling the cluster forever.
const STATS_POLL_MS = 5000
const { data: statsData, isPending: statsPending, isError: statsErrored } = useQuery({
  queryKey: computed(() => agentReadKeys.statsService(serviceId.value)),
  queryFn: ({ signal }) => getServiceStats(serviceId.value, signal),
  refetchInterval: STATS_POLL_MS,
})

const tasks = computed(() => tasksData.value?.items ?? [])
const nodes = computed(() => nodesData.value ?? [])
const auditEvents = computed(() => auditData.value?.events ?? [])
const timelineEntries = computed(() => timelineData.value?.items ?? [])
const refreshRuns = computed(() => refreshHistoryData.value?.items ?? [])

// Activity rows (top 5)
const activityEvents = computed(() => auditEvents.value.slice(0, 5))

const cpuText = computed(() =>
  statsPending.value ? NO_VALUE : formatCpuPercent(statsData.value?.cpuPercent),
)
const memText = computed(() =>
  statsPending.value
    ? NO_VALUE
    : formatMemoryBinary(statsData.value?.memoryBytes),
)

// Explains an em dash instead of hiding it: a failed sample attempt, no running replica to sample,
// or replicas we could not reach. A fully sampled service needs no note. Error takes priority over
// the pending/stale cache TanStack Query keeps around after a failed refetch — otherwise a timeout
// or HTTP 500 would render identically to "no data yet". Replicas on an engine that cannot confirm
// per-container accounting add their own sentence, since partial and unconfirmed can both hold.
const statsNote = computed(() => {
  if (statsErrored.value) return t('workloads.detail.stats.unavailable')
  const stats = statsData.value
  if (!stats) return null
  if (stats.containers === 0) return t('workloads.detail.stats.noRunning')
  const notes: string[] = []
  if (stats.sampled < stats.containers) {
    notes.push(t('workloads.detail.stats.partial', { sampled: stats.sampled, total: stats.containers }))
  }
  if (stats.unconfirmed > 0) {
    notes.push(t('workloads.detail.stats.unconfirmed', { count: stats.unconfirmed }, stats.unconfirmed))
  }

  return notes.length > 0 ? joinSentences(notes) : null
})

// TanStack keeps the last successful sample in cache when a background poll fails, so cpuText and
// memText keep rendering it — statsNote alone (text-only) doesn't mark those figures as
// no-longer-live; this drives a visible marker next to them.
const statsStale = computed(() => statsErrored.value && !!statsData.value)

// Unique node IDs from tasks, including retained shutdown/completed history — used for placement
// display, where showing past locations is the point.
const taskNodeIds = computed(() =>
  [...new Set(tasks.value.map(task => task.nodeId).filter(Boolean) as string[])],
)
const taskNodeNames = computed(() => hostnamesOf(nodes.value, taskNodeIds.value))

// Runtime facts from the service's inspect document (lib/containerInspect.ts, service branch).
const envNames = computed(() => serviceEnvNames(serviceInspect.value))
const constraints = computed(() => serviceConstraints(serviceInspect.value))
const logDriver = computed(() => serviceLogDriver(serviceInspect.value))
const logReadable = computed(() => serviceLogReadable(serviceInspect.value))
const mounts = computed(() => serviceMounts(serviceInspect.value))
const ports = computed(() => servicePorts(serviceInspect.value))
// The spec names each network by id; the Resources page's network list, from the shared cache,
// turns it back into the name an operator recognizes.
const { data: networkList } = useQuery({
  queryKey: networkKeys.list(),
  queryFn: ({ signal }) => listNetworks(signal),
})
const networkNames = computed(() => new Map((networkList.value?.items ?? []).map(net => [net.networkId, net.name])))
const networks = computed(() => serviceNetworks(serviceInspect.value, networkNames.value))
const configNames = computed(() => serviceConfigNames(serviceInspect.value))
const secretNames = computed(() => serviceSecretNames(serviceInspect.value))

const serviceForensics = computed(() => props.service.forensics ?? null)

// Most urgent first; the rules are workloadSignals.ts's.
const signals = computed(() => swarmSignals({
  blocked: props.blocked,
  confirmedOffline: props.confirmedOffline,
  reachabilityUnknown: props.reachabilityUnknown,
  updating: isRolloutMoving(props.workload.rolloutState),
  node: taskNodeNames.value[0] ?? '?',
  // The server's reading, as on a container-backed workload: a pending, complete or updating
  // service has no running replica either, and is not failed.
  failed: props.workload.status === 'failed',
  service: props.service,
  tasks: tasks.value,
  logDriver: logDriver.value,
  logReadable: logReadable.value,
}, t))

// Identity KV rows
// fallow-ignore-next-line complexity
const identityRows = computed(() => {
  const svc = props.service

  return [
    { k: t('workloads.detail.fields.serviceName'), v: svc.name },
    { k: t('workloads.detail.fields.serviceId'), slot: 'service-id', mono: true },
    svc.labels?.['com.docker.compose.service'] ? { k: t('workloads.detail.fields.composeService'), v: svc.labels['com.docker.compose.service'], mono: true } : null,
    svc.labels?.['com.docker.compose.project'] ? { k: t('workloads.detail.fields.composeProject'), v: svc.labels['com.docker.compose.project'], mono: true } : null,
    svc.stackName ? { k: t('workloads.detail.fields.stack'), v: svc.stackName, mono: true } : null,
    // runhold.group, from the projection rather than the label blob: both say the same thing, and
    // reading the one the API lifted keeps the vocabulary in one place.
    props.workload.group ? { k: t('workloads.detail.fields.group'), v: props.workload.group, mono: true } : null,
    { k: t('workloads.detail.fields.source'), slot: 'source' },
    // When Swarm created the service, never when Runhold last collected it: an unknown creation time
    // leaves the row out.
    svc.createdAt ? { k: t('workloads.detail.fields.created'), v: formatDateTime(svc.createdAt), mono: true } : null,
  ].filter(Boolean) as { k: string; v?: string | null; mono?: boolean; slot?: string }[]
})

// Placement KV rows
const placementRows = computed(() => {
  const svc = props.service
  const modeLabel = svc.mode === 'global'
    ? t('workloads.detail.serviceMode.global')
    : svc.mode?.endsWith('-job') ? t('workloads.detail.serviceMode.job') : t('workloads.detail.serviceMode.replicated')

  // No Platform row: the service reports none, and an unknown field is omitted rather than shown
  // as a dash. The update state is the Image & update card's, not placement's.
  return [
    { k: t('workloads.detail.fields.mode'), v: modeLabel },
    { k: t('workloads.detail.fields.nodes'), slot: 'nodes' },
    { k: t('workloads.detail.fields.replicas'), v: placementReplicasLabel({ ...svc, jobProgress: props.workload.jobProgress }, t), mono: true },
  ]
})
</script>

<template>
  <SignalStack :signals="signals" />

  <!-- Section grid -->
  <div class="wd-grid">
    <!-- Image & update (col-8) -->
    <div class="col-8">
      <ImageUpdateSection
        :service="service"
        :workload="workload"
        :refresh="refresh"
        @refresh="emit('refresh')"
      />
    </div>

    <!-- Identity & ownership (col-4) -->
    <div class="col-4">
      <Section :title="t('workloads.detail.sections.identity')">
        <template #icon>
          <IdCard :size="16" />
        </template>
        <KV :rows="identityRows">
          <template #service-id>
            <CopyableId
              :value="service.serviceId"
              :what="t('workloads.detail.fields.serviceId')"
            />
          </template>
          <template #source>
            <span class="typechip">{{ t('workloads.detail.ownership.swarm') }}</span>
          </template>
        </KV>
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
      <PlacementSection
        :rows="placementRows"
        :task-node-ids="taskNodeIds"
        :constraints="constraints"
      />
    </div>

    <!-- Runtime resources (col-8) -->
    <div class="col-8">
      <RuntimeResourcesSection
        :cpu-text="cpuText"
        :mem-text="memText"
        :stats-stale="statsStale"
        :stats-sampled-at="statsData?.sampledAt"
        :stats-note="statsNote"
        :ports="ports"
        :networks="networks"
        :mounts="mounts"
      />
    </div>

    <!-- Configuration metadata (col-6) -->
    <div class="col-6">
      <ConfigurationSection
        :labels="service.labels ?? {}"
        :env-names="envNames"
        :config-names="configNames"
        :secret-names="secretNames"
      />
    </div>

    <!-- Logs support (col-6) -->
    <div class="col-6">
      <Section :title="t('workloads.detail.sections.logs')">
        <template #icon>
          <ScrollText :size="16" />
        </template>
        <LogsSupport
          :driver="logDriver"
          :available="logReadable"
          :blocked="blocked"
          @open-logs="emit('openLogs')"
        />
      </Section>
    </div>

    <!-- Instances (col-12) -->
    <div class="col-12">
      <TaskInstancesSection
        :service-name="service.name"
        :instances="tasks"
        @open="emit('openTask', $event)"
      />
    </div>

    <!-- Recent activity (col-6) -->
    <div class="col-6">
      <ActivitySection
        :title="t('workloads.detail.sections.activity')"
        :events="activityEvents"
        :empty-text="t('workloads.detail.noChanges')"
      />
    </div>

    <!-- Event timeline (col-6) -->
    <div class="col-6">
      <TimelineSection
        :timeline-entries="timelineEntries"
        :timeline-pending="timelinePending"
        :timeline-errored="timelineErrored"
      />
    </div>
  </div>
</template>
