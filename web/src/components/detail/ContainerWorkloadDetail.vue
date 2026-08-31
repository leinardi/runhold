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
import { Boxes, History, Layers, MapPin, ScrollText, Settings2 } from '@lucide/vue'
import { containerKeys, getContainer, inspectContainer, listContainers, type Container } from '@/api/containers'
import { auditKeys, listAuditEvents, type AuditEvent } from '@/api/audit'
import type { Workload } from '@/api/workloads'
import type { ComposeIdentity, StandaloneIdentity } from '@/lib/workloadId'
import {
  inspectEnvNames,
  inspectLogDriver,
  inspectMounts,
  inspectNetworks,
  inspectPorts,
} from '@/lib/containerInspect'
import { formatDigest } from '@/lib/digest'
import { toStatus } from '@/lib/statusMap'
import Section from './Section.vue'
import KV from './KV.vue'
import ChipList from './ChipList.vue'
import CopyableId from './CopyableId.vue'
import LogsSupport from './LogsSupport.vue'
import MountsTable from './MountsTable.vue'
import NetworksTable from './NetworksTable.vue'
import PortsTable from './PortsTable.vue'
import NodeChip from '../NodeChip.vue'
import StatusBadge from '../StatusBadge.vue'
import UpdateBadge from '../UpdateBadge.vue'

const props = defineProps<{
  workload: Workload
  identity: ComposeIdentity | StandaloneIdentity
  blocked: boolean
  blockedReason?: string | undefined
}>()

const { t } = useI18n()
const router = useRouter()

const isCompose = computed(() => props.identity.kind === 'compose')

// A Compose service is (agent, project, service) — the server filters on all three, because a
// project name is not unique across nodes and a service name is not unique across projects.
const listParams = computed(() =>
  props.identity.kind === 'compose'
    ? {
        agentId: props.identity.agentId,
        composeProject: props.identity.project,
        composeService: props.identity.service,
      }
    : {},
)

const { data: composeInstances, isPending: composePending } = useQuery({
  queryKey: computed(() => containerKeys.list(listParams.value)),
  queryFn: ({ signal }) => listContainers(listParams.value, signal),
  enabled: isCompose,
})

const standaloneId = computed(() =>
  props.identity.kind === 'standalone' ? props.identity.containerId : '',
)

const { data: standaloneInstance, isPending: standalonePending } = useQuery({
  queryKey: computed(() => containerKeys.detail(standaloneId.value)),
  queryFn: ({ signal }) => getContainer(standaloneId.value, signal),
  enabled: computed(() => !!standaloneId.value),
})

const instancesPending = computed(() =>
  isCompose.value ? composePending.value : standalonePending.value,
)

const instances = computed<Container[]>(() => {
  if (isCompose.value) return composeInstances.value?.items ?? []

  return standaloneInstance.value ? [standaloneInstance.value] : []
})

// One instance stands in for the group's runtime shape: inspecting every backing container would
// fan out a request per instance on every page load. Which one is named in the section header, so
// the reader knows whose ports and mounts these are rather than assuming they describe all of them.
const representative = computed<Container | undefined>(
  () => instances.value.find((c) => c.status === 'running') ?? instances.value[0],
)

const { data: inspectData } = useQuery({
  queryKey: computed(() => [...containerKeys.detail(representative.value?.containerId ?? ''), 'inspect']),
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
  queryKey: computed(() => [...auditKeys.all, 'workload-instances', auditTargets.value]),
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

const identityRows = computed(() => {
  const rows: { k: string; v: string; mono?: boolean }[] = []

  if (props.identity.kind === 'compose') {
    rows.push({ k: t('workloads.detail.fields.composeProject'), v: props.identity.project })
    rows.push({ k: t('workloads.detail.fields.composeService'), v: props.identity.service })
    rows.push({
      k: t('workloads.detail.fields.instanceCount'),
      v: String(instances.value.length),
    })
  } else {
    rows.push({
      k: t('workloads.detail.fields.containerName'),
      v: representative.value?.name.replace(/^\//, '') ?? props.workload.name,
    })
  }

  rows.push({
    k: t('workloads.detail.fields.ownership'),
    v: isCompose.value
      ? t('workloads.detail.ownership.compose')
      : t('workloads.detail.ownership.standalone'),
  })

  return rows
})

const imageRows = computed(() => {
  const rows: { k: string; v: string; mono?: boolean }[] = []

  if (props.workload.imageState === 'mixed') {
    // No single image is running, so none is named: the list is the answer. Each row carries its
    // index in the label, because a repeated label is a repeated key.
    const refs = props.workload.imageRefs ?? []
    refs.forEach((ref, idx) => {
      rows.push({
        k: t('workloads.detail.fields.imageNth', { n: idx + 1, total: refs.length }),
        v: ref,
        mono: true,
      })
    })
  } else {
    rows.push({ k: t('workloads.detail.fields.image'), v: props.workload.imageRef, mono: true })
  }

  const digest = props.workload.imageDigest ?? representative.value?.imageDigest
  if (digest) {
    rows.push({ k: t('workloads.detail.fields.running'), v: formatDigest(digest), mono: true })
  }

  return rows
})

function fmtUptime(startedAt: string | null | undefined): string {
  if (!startedAt) return '—'

  const ms = Date.now() - new Date(startedAt).getTime()
  if (ms < 0) return '—'

  const mins = Math.floor(ms / 60000)
  if (mins < 60) return `${mins}m`

  const hours = Math.floor(mins / 60)
  if (hours < 24) return `${hours}h`

  return `${Math.floor(hours / 24)}d`
}

function instanceHealth(instance: Container): string {
  if (instance.healthStatus) return instance.healthStatus
  if (instance.restartCount > 0) {
    return t('workloads.detail.instances.restarts', { count: instance.restartCount })
  }

  return '—'
}

function openInstance(instance: Container) {
  void router.push({ name: 'container-detail', params: { containerId: instance.containerId } })
}

function fmtEventTime(value: string): string {
  return new Date(value).toLocaleString()
}
</script>

<template>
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
          />
        </template>
        <KV :rows="imageRows" />
        <p
          v-if="workload.refreshBlockedReason"
          class="spec-note"
        >
          {{ workload.refreshBlockedReason }}
        </p>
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
        <h4 class="sub-h">
          {{ t('workloads.detail.fields.ports') }}
        </h4>
        <PortsTable
          :ports="ports"
          :empty="t('workloads.detail.emptyPorts')"
        />
        <h4 class="sub-h">
          {{ t('workloads.detail.fields.networks') }}
        </h4>
        <NetworksTable
          :networks="networks"
          :empty="t('workloads.detail.emptyNetworks')"
        />
        <h4 class="sub-h">
          {{ t('workloads.detail.fields.mounts') }}
        </h4>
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
        <h4 class="sub-h">
          {{ t('workloads.detail.config.labelsHeading') }}
        </h4>
        <ChipList
          :items="labels"
          kind="label"
          :empty="t('workloads.detail.config.noLabels')"
        />
        <h4 class="sub-h">
          {{ t('workloads.detail.config.envHeading') }}
          <span class="faint">{{ t('workloads.detail.config.envRedactedNote') }}</span>
        </h4>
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
        <!-- Blocked unconditionally, and with no open-logs handler: the runtime drawer that button
             opens is service-scoped, so on a container-backed workload the click would do nothing.
             The instance-scoped logs arrive with the instance actions (4.6); until then the section
             states the driver and says why it cannot open them. -->
        <LogsSupport
          :driver="logDriver"
          blocked
        />
        <p class="spec-note">
          {{ t('workloads.detail.actionReason.instanceActionsPending') }}
        </p>
      </Section>
    </div>

    <!-- Instances -->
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
                v-for="instance in instances"
                :key="instance.containerId"
                class="rowlink"
                tabindex="0"
                role="button"
                @click="openInstance(instance)"
                @keydown.enter="openInstance(instance)"
                @keydown.space.prevent="openInstance(instance)"
              >
                <th
                  scope="row"
                  class="rowhead mono"
                  :data-label="t('workloads.detail.tableHeaders.instance')"
                >
                  {{ instance.name.replace(/^\//, '') }}
                </th>
                <td :data-label="t('workloads.detail.tableHeaders.node')">
                  <NodeChip
                    v-if="instance.nodeId"
                    :node-id="instance.nodeId"
                  />
                  <span
                    v-else
                    class="faint"
                  >—</span>
                </td>
                <td :data-label="t('workloads.detail.tableHeaders.state')">
                  <StatusBadge :status="toStatus(instance.status)" />
                </td>
                <td :data-label="t('workloads.detail.tableHeaders.health')">
                  {{ instanceHealth(instance) }}
                </td>
                <td
                  class="num"
                  :data-label="t('workloads.detail.tableHeaders.uptime')"
                >
                  {{ fmtUptime(instance.startedAt) }}
                </td>
                <td
                  class="mono dig"
                  :data-label="t('workloads.detail.tableHeaders.digest')"
                >
                  {{ formatDigest(instance.imageDigest) }}
                </td>
              </tr>
              <tr v-if="!instances.length && !instancesPending">
                <td
                  colspan="6"
                  class="empty-cell"
                >
                  {{ t('workloads.detail.noInstances') }}
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <p
          v-if="blocked && blockedReason"
          class="spec-note"
        >
          {{ blockedReason }}
        </p>
      </Section>
    </div>

    <!-- Recent activity -->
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

.sub-h {
  font-size: var(--text-caption);
  font-weight: var(--weight-semibold);
  color: var(--fg-muted);
  margin: var(--space-3) 0 var(--space-1-5);
  text-transform: uppercase;
  letter-spacing: 0.04em;
}

.sub-h:first-child {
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

.act-mini {
  display: flex;
  flex-direction: column;
  gap: var(--space-1-5);
}

.am-row {
  display: flex;
  align-items: baseline;
  gap: var(--space-2);
  font-size: var(--text-sm);
}

.am-t {
  font-size: var(--text-caption);
  color: var(--fg-faint);
  font-family: var(--font-mono);
}

.am-detail {
  color: var(--fg-subtle);
}
</style>
