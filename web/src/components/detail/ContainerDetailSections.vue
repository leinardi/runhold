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
import {
  Copy,
  Gauge,
  GitBranch,
  HardDrive,
  IdCard,
  ScrollText,
  Server,
  Terminal,
} from '@lucide/vue'
import { containerKeys, listContainers, type Container } from '@/api/containers'
import { auditKeys, listAuditEvents } from '@/api/audit'
import { agentKeys, listAgents } from '@/api/agents'
import { listNodes, nodeKeys } from '@/api/nodes'
import { listTasks, taskKeys } from '@/api/tasks'
import type { Service } from '@/api/services'
import { useContainerDetailRows } from '@/composables/useContainerDetailRows'
import { useContainerInspectFacts } from '@/composables/useContainerInspectFacts'
import { isAgentUnreachable } from '@/composables/useAgentReachability'
import Section from '@/components/detail/Section.vue'
import ContainerSignals from '@/components/detail/ContainerSignals.vue'
import ContainerRuntimeSection from '@/components/detail/ContainerRuntimeSection.vue'
import ContainerTimingSection from '@/components/detail/ContainerTimingSection.vue'
import ContainerImageSection from '@/components/detail/ContainerImageSection.vue'
import ContainerNetworkSection from '@/components/detail/ContainerNetworkSection.vue'
import ContainerMetadataSection from '@/components/detail/ContainerMetadataSection.vue'
import ActivitySection from '@/components/detail/ActivitySection.vue'
import KV from '@/components/detail/KV.vue'
import MountsTable from '@/components/detail/MountsTable.vue'
import LogsSupport from '@/components/detail/LogsSupport.vue'
import SiblingList from '@/components/detail/SiblingList.vue'

const props = defineProps<{
  container: Container
  /** The Swarm service that owns this container, if any. */
  parentService: Service | null
  agentStatus: 'online' | 'degraded' | 'offline' | 'unknown'
  /** The workload page this container's parent resolves to, for the ownership signal's link. */
  parentWorkloadId: string | null
  parentWorkloadName: string | null
}>()

const emit = defineEmits<{
  openLogs: []
  openNode: []
  openParentWorkload: []
  openContainer: [containerId: string]
  openTask: [taskId: string]
}>()

const { t } = useI18n()

const containerId = computed(() => props.container.containerId)
const isOffline = computed(() => isAgentUnreachable(props.agentStatus))

const facts = useContainerInspectFacts(containerId)

const { data: auditData } = useQuery({
  queryKey: computed(() => auditKeys.list({ targetId: containerId.value, limit: 10 })),
  queryFn: ({ signal }) => listAuditEvents({ targetId: containerId.value, limit: 10 }, signal),
})

const { data: agentsData } = useQuery({
  queryKey: agentKeys.list(),
  queryFn: ({ signal }) => listAgents(signal),
})

const { data: nodesData } = useQuery({
  queryKey: nodeKeys.list(),
  queryFn: ({ signal }) => listNodes({}, signal),
})

const parentServiceId = computed(() => props.container.serviceId ?? null)

const { data: tasksData } = useQuery({
  queryKey: computed(() => taskKeys.list({ serviceId: parentServiceId.value ?? undefined })),
  queryFn: ({ signal }) => listTasks({ serviceId: parentServiceId.value ?? undefined }, signal),
  enabled: computed(() => !!parentServiceId.value),
})

// Siblings of a Compose container are the other containers of the same Compose service — the same
// question the parent workload's instances view answers, asked from the instance side.
const composeSiblingParams = computed(() => {
  const cont = props.container

  return cont.agentId && cont.composeProject && cont.composeService && !cont.serviceId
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

// Namespaced away from containerKeys.list: with no parent the params hash to {}, which is the key
// the dashboard and the containers page fill with the whole container list. A disabled query does
// not fetch but still reads whatever sits under its key, so sharing it would render every container
// in the cluster as this one's siblings.
const { data: siblingsData } = useQuery({
  queryKey: computed(() => [...containerKeys.all, 'siblings', 'service', parentServiceId.value ?? '']),
  queryFn: ({ signal }) => listContainers({ serviceId: parentServiceId.value ?? undefined }, signal),
  enabled: computed(() => !!parentServiceId.value),
})

const auditEvents = computed(() => auditData.value?.events ?? [])
const agents = computed(() => agentsData.value ?? [])
const nodes = computed(() => nodesData.value ?? [])

const containerAgent = computed(() => agents.value.find(a => a.agentId === props.container.agentId))
const containerNode = computed(() =>
  props.container.nodeId ? nodes.value.find(n => n.nodeId === props.container.nodeId) : undefined,
)

const swarmTask = computed(() =>
  props.container.taskId
    ? (tasksData.value?.items ?? []).find(task => task.taskId === props.container.taskId)
    : undefined,
)

const SIBLING_LABEL_MAX = 20

// fallow-ignore-next-line complexity
const siblings = computed(() => {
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
      label: sibling.name.length > SIBLING_LABEL_MAX
        ? sibling.name.slice(0, SIBLING_LABEL_MAX) + '…'
        : sibling.name,
      isCurrent: sibling.containerId === props.container.containerId,
      hasContainer: true,
    })
  }
  for (const task of tasksData.value?.items ?? []) {
    if (!task.containerId) {
      result.push({
        id: task.taskId,
        label: `${props.parentService?.name ?? '?'}.${task.slot ?? '?'}`,
        isCurrent: false,
        hasContainer: false,
      })
    }
  }

  return result
})

// Release detection answers per image reference, and a task's reference is its service's — so this
// container's newer-release answer is the parent's, not one of its own.
const hasDigestDrift = computed(() => {
  const own = props.container.imageDigest
  const parent = props.parentService?.imageDigest

  return !!(own && parent && own !== parent)
})

const { identityRows, ownershipRows, nodeRows, processRows, limitRows } = useContainerDetailRows({
  container: computed(() => props.container),
  parentService: computed(() => props.parentService),
  agentStatus: computed(() => props.agentStatus),
  swarmTask,
  containerAgent,
  containerNode,
  facts,
})
</script>

<template>
  <ContainerSignals
    :container="container"
    :agent-status="agentStatus"
    :swarm-task="swarmTask"
    :log-driver="facts.logDriver.value"
    :node-label="containerNode?.hostname ?? container.nodeId ?? '?'"
    :parent-workload-id="parentWorkloadId"
    :parent-workload-name="parentWorkloadName"
    @open-node="emit('openNode')"
    @open-parent-workload="emit('openParentWorkload')"
  />

  <!-- 12-column section grid -->
  <div class="wd-grid">
    <!-- Identity (col-4) -->
    <div class="col-4">
      <Section :title="t('containers.detail.sections.identity')">
        <template #icon>
          <IdCard :size="16" />
        </template>
        <KV :rows="identityRows" />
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
        <KV :rows="nodeRows" />
      </Section>
    </div>

    <!-- Runtime status (col-6) -->
    <div class="col-6">
      <ContainerRuntimeSection
        :container="container"
        :swarm-task="swarmTask"
      />
    </div>

    <!-- Timing (col-6) -->
    <div class="col-6">
      <ContainerTimingSection
        :container="container"
        :finished-at="swarmTask?.finishedAt"
      />
    </div>

    <!-- Image (col-6) -->
    <div class="col-6">
      <ContainerImageSection
        :container="container"
        :platform="facts.platform.value"
        :workload-update-state="parentService?.updateState ?? undefined"
        :workload-decision="parentService?.decision ?? undefined"
        :workload-reason="parentService?.reason ?? undefined"
        :workload-release="parentService?.release ?? undefined"
        :has-digest-drift="hasDigestDrift"
        :repo-digests="facts.repoDigests.value"
      />
    </div>

    <!-- Network (col-6) -->
    <div class="col-6">
      <ContainerNetworkSection
        :networks="facts.networks.value"
        :published-ports="facts.publishedPorts.value"
      />
    </div>

    <!-- Storage (col-6) -->
    <div class="col-6">
      <Section :title="t('containers.detail.sections.storage')">
        <template #icon>
          <HardDrive :size="16" />
        </template>
        <MountsTable :mounts="facts.mounts.value" />
      </Section>
    </div>

    <!-- Process (col-6) -->
    <div class="col-6">
      <Section :title="t('containers.detail.sections.process')">
        <template #icon>
          <Terminal :size="16" />
        </template>
        <KV :rows="processRows" />
      </Section>
    </div>

    <!-- Resource limits (col-4) -->
    <div class="col-4">
      <Section :title="t('containers.detail.sections.limits')">
        <template #icon>
          <Gauge :size="16" />
        </template>
        <KV :rows="limitRows" />
      </Section>
    </div>

    <!-- Logs support (col-4) -->
    <div class="col-4">
      <Section :title="t('containers.detail.sections.logs')">
        <template #icon>
          <ScrollText :size="16" />
        </template>
        <LogsSupport
          :driver="facts.logDriver.value"
          :blocked="isOffline"
          @open-logs="emit('openLogs')"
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
          @open-container="id => emit('openContainer', id)"
          @open-task="id => emit('openTask', id)"
        />
      </Section>
    </div>

    <!-- Metadata (col-6) -->
    <div class="col-6">
      <ContainerMetadataSection
        :labels="container.labels ?? {}"
        :env-names="facts.envNames.value"
      />
    </div>

    <!-- Recent activity (col-6) -->
    <div class="col-6">
      <ActivitySection
        :title="t('containers.detail.sections.activity')"
        :events="auditEvents"
        :empty-text="t('containers.detail.noActivity')"
      />
    </div>
  </div>
</template>
