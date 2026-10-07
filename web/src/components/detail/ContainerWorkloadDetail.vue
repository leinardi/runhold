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

<!--
  - The section grid for a workload backed by containers — a Compose service or a standalone
  - container. It is a sibling of the Swarm grid rather than a set of conditionals inside it,
  - because the two share almost no data source: this one reads containers and container inspect,
  - the Swarm one reads a service, its tasks, its rollout forensics and its refresh history.
  -
  - Sections with no analogue here are absent rather than empty. A Compose service has no Swarm
  - rollout, no service-level refresh history and no placement constraints, and rendering those as
  - "—" would state that Runhold looked and found nothing, which is a different claim from "this
  - does not exist for this kind of workload".
  -->
<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { useQuery } from '@tanstack/vue-query'
import { Boxes, Layers, MapPin, ScrollText, Settings2 } from '@lucide/vue'
import { agentReadKeys } from '@/api/agentReads'
import { inspectContainer, type Container } from '@/api/containers'
import { auditKeys, listAuditEvents, type AuditEvent } from '@/api/audit'
import type { Workload } from '@/api/workloads'
import type { ComposeIdentity, StandaloneIdentity } from '@/lib/workloadId'
import { useWorkloadInstances } from '@/composables/useWorkloadInstances'
import { inspectEnvNames, inspectLogDriver, inspectMounts, inspectNetworks, inspectPorts } from '@/lib/containerInspect'
import Section from './Section.vue'
import InstancesSection from './InstancesSection.vue'
import KV from './KV.vue'
import ChipList from './ChipList.vue'
import CopyableId from './CopyableId.vue'
import LogsSupport from './LogsSupport.vue'
import MountsTable from './MountsTable.vue'
import NetworksTable from './NetworksTable.vue'
import PortsTable from './PortsTable.vue'
import NodeChip from '../NodeChip.vue'
import UpdateBadge from '../UpdateBadge.vue'
import { containerIdentityRows } from './containerIdentityRows'
import { containerWorkloadSignals } from './workloadSignals'
import SignalStack from './SignalStack.vue'
import ImageUpdatePanel from './ImageUpdatePanel.vue'
import type { ActionState } from '@/composables/useWorkloadActionReasons'
import ActivitySection from './ActivitySection.vue'
import type { InstanceAction } from './InstanceActionDialog.vue'

const props = defineProps<{
  workload: Workload
  identity: ComposeIdentity | StandaloneIdentity
  blocked: boolean
  blockedReason?: string | undefined
  /** The action bar's Refresh digest gate, which the Image & update card's button shares. */
  refresh: ActionState
  /** The action bar's Restart, Stop or Remove, for the sole instance's row to confirm. */
  instanceRequest?: { action: InstanceAction; seq: number } | null
}>()

// Logs and a terminal are container-scoped, so the page opens its container drawer for whichever
// instance the row names.
const emit = defineEmits<{
  'open-runtime': [payload: { containerId: string; name: string; tab: 'logs' | 'terminal' }]
  refresh: []
}>()

const { t } = useI18n()
const router = useRouter()

const isCompose = computed(() => props.identity.kind === 'compose')

// The same list the page's action bar reads, through the same query keys — see
// useWorkloadInstances.
const { instances, pending: instancesPending, refresh: refreshInstances } = useWorkloadInstances(() => props.identity)

// The action bar's sole-instance request for the rows. Bound through the script because fallow does
// not read this template's later bindings and would call the prop unused.
const instanceRequest = computed(() => props.instanceRequest)

// One instance stands in for the group's runtime shape: inspecting every backing container would
// fan out a request per instance on every page load. Which one is named in the section header, so
// the reader knows whose ports and mounts these are rather than assuming they describe all of them.
const representative = computed<Container | undefined>(
  () => instances.value.find((c) => c.status === 'running') ?? instances.value[0],
)

const { data: inspectData } = useQuery({
  queryKey: computed(() => agentReadKeys.inspectContainer(representative.value?.containerId ?? '')),
  queryFn: ({ signal }) => inspectContainer(representative.value!.containerId, signal),
  enabled: computed(() => !!representative.value),
})

// Audit is per target, and these workloads' actions are recorded against the container they ran
// against. Capped so a large project does not turn one page load into a request per instance.
const AUDIT_INSTANCE_CAP = 5

const auditTargets = computed(() =>
  instances.value.slice(0, AUDIT_INSTANCE_CAP).map((c) => c.containerId),
)

const { data: auditData } = useQuery({
  queryKey: computed(() => auditKeys.workloadInstances(auditTargets.value)),
  queryFn: async ({ signal }) => {
    const pages = await Promise.all(
      auditTargets.value.map((id) => listAuditEvents({ targetId: id, limit: 5 }, signal)),
    )

    return pages.flatMap((page) => page.events)
  },
  enabled: computed(() => auditTargets.value.length > 0),
})

const activityEvents = computed<AuditEvent[]>(() =>
  [...(auditData.value ?? [])]
    .sort((a, b) => b.startedAt.localeCompare(a.startedAt))
    .slice(0, 5),
)

const envNames = computed(() => inspectEnvNames(inspectData.value))
const mounts = computed(() => inspectMounts(inspectData.value))
const networks = computed(() => inspectNetworks(inspectData.value))
const ports = computed(() => inspectPorts(inspectData.value))
const logDriver = computed(() => inspectLogDriver(inspectData.value))

const labels = computed(() => representative.value?.labels ?? {})

const identityRows = computed(() => containerIdentityRows({
  identity: props.identity,
  instanceCount: instances.value.length,
  containerName: representative.value?.name.replace(/^\//, '') ?? props.workload.name,
  group: props.workload.group,
}, t))

// The banners a container-backed workload can raise, above its sections as on a Swarm service.
const signals = computed(() => containerWorkloadSignals({
  blocked: props.blocked,
  node: props.workload.nodes[0] ?? '?',
  failed: props.workload.status === 'failed',
  running: props.workload.replicasRunning ?? 0,
  desired: props.workload.replicasDesired ?? 0,
  logDriver: logDriver.value,
}, t))

// Mixed instances have no single reference or digest: every reference in play is listed instead.
const imageRefs = computed(() =>
  props.workload.imageState === 'mixed' ? (props.workload.imageRefs ?? []) : [props.workload.imageRef],
)

function openInstance(containerId: string) {
  void router.push({ name: 'container-detail', params: { containerId } })
}
</script>

<template>
  <SignalStack :signals="signals" />
  <div class="wd-grid">
    <!-- Image & update -->
    <div class="col-8">
      <Section :title="t('workloads.detail.sections.imageUpdate')">
        <template #icon>
          <Layers :size="16" />
        </template>
        <template #right>
          <UpdateBadge
            :update-status="workload.updateState ?? undefined"
            :decision="workload.updateDecision ?? undefined"
            :reason="workload.updateReason ?? undefined"
            :release="workload.release"
          />
        </template>
        <ImageUpdatePanel
          :image-refs="imageRefs"
          :running-digest="workload.imageDigest ?? representative?.imageDigest"
          :remote-digest="workload.remoteDigest"
          :update-state="workload.updateState"
          :decision="workload.updateDecision"
          :reason="workload.updateReason"
          :release="workload.release"
          :refresh="refresh"
          :refresh-unavailable="workload.refreshBlockedReason"
          @refresh="emit('refresh')"
        />
      </Section>
    </div>

    <!-- Identity & ownership -->
    <div class="col-4">
      <Section :title="t('workloads.detail.sections.identity')">
        <template #icon>
          <Boxes :size="16" />
        </template>
        <KV :rows="identityRows" />
        <div
          v-if="representative"
          class="ids"
        >
          <span class="k">{{ t('workloads.detail.fields.containerId') }}</span>
          <CopyableId
            :value="representative.containerId"
            short
            :what="t('workloads.detail.fields.containerId')"
          />
        </div>
      </Section>
    </div>

    <!-- Placement -->
    <div class="col-4">
      <Section :title="t('workloads.detail.sections.placement')">
        <template #icon>
          <MapPin :size="16" />
        </template>
        <div class="nodes">
          <NodeChip
            v-for="node in workload.nodes"
            :key="node"
            :fallback="node"
          />
          <span
            v-if="!workload.nodes.length"
            class="faint"
          >—</span>
        </div>
      </Section>
    </div>

    <!-- Runtime resources. CPU and memory are sampled per container by Container Detail, which the
         instance rows link to; sampling every instance from here would fan the cluster out on
         every page load, so this section carries the shape rather than the load. -->
    <div class="col-8">
      <Section
        :title="t('workloads.detail.sections.runtime')"
      >
        <template #icon>
          <Settings2 :size="16" />
        </template>
        <p
          v-if="representative"
          class="spec-note"
        >
          {{ t('workloads.detail.runtimeFromInstance', { name: representative.name.replace(/^\//, '') }) }}
        </p>
        <div class="section-label">
          {{ t('workloads.detail.fields.publishedPorts') }}
        </div>
        <PortsTable
          :ports="ports"
          :empty="t('workloads.detail.emptyPorts')"
        />
        <div class="section-label">
          {{ t('workloads.detail.fields.networks') }}
        </div>
        <NetworksTable
          :networks="networks"
          :empty="t('workloads.detail.emptyNetworks')"
        />
        <div class="section-label">
          {{ t('workloads.detail.fields.mounts') }}
        </div>
        <MountsTable
          :mounts="mounts"
          :empty="t('workloads.detail.emptyMounts')"
        />
      </Section>
    </div>

    <!-- Configuration metadata -->
    <div class="col-6">
      <Section :title="t('workloads.detail.sections.configuration')">
        <template #icon>
          <Settings2 :size="16" />
        </template>
        <div class="section-label">
          {{ t('workloads.detail.config.labelsHeading') }}
        </div>
        <ChipList
          :items="labels"
          kind="label"
          :empty="t('workloads.detail.config.noLabels')"
        />
        <div class="section-label">
          {{ t('workloads.detail.config.envHeading') }}
          <span class="faint">{{ t('workloads.detail.config.envRedactedNote') }}</span>
        </div>
        <ChipList
          :items="envNames"
          kind="env"
          redacted
          :empty="t('workloads.detail.config.noEnv')"
        />
      </Section>
    </div>

    <!-- Logs support -->
    <div class="col-6">
      <Section :title="t('workloads.detail.sections.logs')">
        <template #icon>
          <ScrollText :size="16" />
        </template>
        <!-- Blocked here, and with no open-logs handler: logs for this kind of workload are read
             from an instance, and the Instances section opens them against the container the row
             names. A workload-level button would have no stream to attach to. -->
        <LogsSupport
          :driver="logDriver"
          blocked
        />
        <p class="spec-note">
          {{ t('workloads.detail.logsFromInstance') }}
        </p>
      </Section>
    </div>

    <!-- Instances, with their own actions: instance-scoped by default, "all instances" as a
         separate confirmed run. -->
    <div class="col-12">
      <InstancesSection
        :workload-name="workload.name"
        :is-compose="isCompose"
        :blocked="blocked"
        :blocked-reason="blockedReason"
        :instances="instances"
        :pending="instancesPending"
        :refresh="refreshInstances"
        :request="instanceRequest"
        @open-instance="openInstance"
        @open-runtime="(payload) => emit('open-runtime', payload)"
      />
    </div>

    <!-- Recent activity -->
    <div class="col-6">
      <ActivitySection
        :title="t('workloads.detail.sections.activity')"
        :events="activityEvents"
        :empty-text="t('workloads.detail.noChanges')"
      />
    </div>
  </div>
</template>

<style scoped>
.wd-grid {
  display: grid;
  grid-template-columns: repeat(12, 1fr);
  gap: var(--space-3-5);
}

.col-4 { grid-column: span 4; }
.col-6 { grid-column: span 6; }
.col-8 { grid-column: span 8; }
.col-12 { grid-column: span 12; }

@media (max-width: 1100px) {
  .col-4,
  .col-6,
  .col-8 { grid-column: span 12; }
}

.section-label {
  font-family: var(--font-cond);
  font-size: var(--text-nano);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  color: var(--fg-faint);
  margin: var(--space-3) 0 var(--space-1);
}

.section-label:first-child {
  margin-top: 0;
}

.spec-note {
  font-size: var(--text-caption);
  color: var(--fg-faint);
  margin: var(--space-2) 0 0;
}

.spec-empty {
  font-size: var(--text-sm);
  color: var(--fg-faint);
  margin: 0;
}

.nodes {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-1-5);
}

.ids {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  margin-top: var(--space-2);
}

.ids .k,
.faint {
  font-size: var(--text-caption);
  color: var(--fg-faint);
}

.tbl-wrap {
  overflow-x: auto;
}

.tbl {
  width: 100%;
  border-collapse: collapse;
  font-size: var(--text-sm);
}

.tbl th,
.tbl td {
  text-align: left;
  padding: var(--space-2) var(--space-3);
  border-bottom: 1px solid var(--border-subtle);
}

.tbl thead th {
  font-size: var(--text-caption);
  font-weight: var(--weight-semibold);
  color: var(--fg-faint);
  text-transform: uppercase;
  letter-spacing: 0.04em;
}

.tbl .num {
  text-align: right;
}

.rowlink {
  cursor: pointer;
}

.rowlink:hover {
  background: var(--surface-2);
}

.rowlink:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: -2px;
}

.mono {
  font-family: var(--font-mono);
}

.dig {
  color: var(--fg-subtle);
}

.empty-cell {
  color: var(--fg-faint);
  text-align: center;
  padding: var(--space-5) 0;
}
</style>
