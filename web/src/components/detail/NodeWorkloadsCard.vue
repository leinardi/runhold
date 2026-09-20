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
import { Boxes } from '@lucide/vue'
import { listTasks, taskKeys } from '@/api/tasks'
import { listServices, serviceKeys } from '@/api/services'
import { imageKeys, listImages } from '@/api/images'
import Section from '@/components/detail/Section.vue'
import StatusBadge from '@/components/StatusBadge.vue'

const props = defineProps<{
  nodeId: string
  /** From the node projection — the container count the card header reports beside the workloads. */
  containerCount: number | null | undefined
}>()

const emit = defineEmits<{ openWorkload: [serviceId: string] }>()

const { t } = useI18n()

const TASK_LIMIT = 50
const SERVICE_LIMIT = 200

const { data: tasksData } = useQuery({
  queryKey: computed(() => taskKeys.list({ nodeId: props.nodeId })),
  queryFn: ({ signal }) => listTasks({ nodeId: props.nodeId, limit: TASK_LIMIT }, signal),
})

const { data: servicesData } = useQuery({
  queryKey: serviceKeys.list(),
  queryFn: ({ signal }) => listServices({ limit: SERVICE_LIMIT }, signal),
})

const { data: imagesData } = useQuery({
  queryKey: imageKeys.list(),
  queryFn: ({ signal }) => listImages(signal),
})

// The image inventory answers per node, so the architecture shown beside an image reference is the
// one this node actually pulled — not whatever the first node in the list reported.
// fallow-ignore-next-line complexity
const platformByImageRef = computed<Map<string, string>>(() => {
  const result = new Map<string, string>()
  for (const img of imagesData.value?.items ?? []) {
    const match = (img.nodes ?? []).find((n) => n.nodeId === props.nodeId)
    if (match?.platform) result.set(img.imageRef, match.platform)
  }

  return result
})

const localServiceIds = computed(() => {
  const tasks = tasksData.value?.items ?? []

  return new Set(tasks.filter((task) => task.nodeId === props.nodeId).map((task) => task.serviceId))
})

const nodeServices = computed(() => {
  if (!servicesData.value) return []

  return (servicesData.value.items ?? []).filter((svc) => localServiceIds.value.has(svc.serviceId))
})
</script>

<template>
  <Section
    :title="t('nodes.detail.card.workloadsOnNode')"
    :pad="false"
  >
    <template #icon>
      <Boxes
        :size="16"
        :stroke-width="1.75"
      />
    </template>
    <template #right>
      <span class="subtle section-count">{{ t('nodes.detail.card.workloadCount', { n: nodeServices.length, containers: containerCount ?? '—' }) }}</span>
    </template>
    <div class="tbl-wrap">
      <table class="tbl flip">
        <thead>
          <tr>
            <th>{{ t('nodes.detail.tableHeaders.workload') }}</th>
            <th>{{ t('nodes.detail.tableHeaders.image') }}</th>
            <th>{{ t('nodes.detail.tableHeaders.state') }}</th>
            <th class="num">
              {{ t('nodes.detail.tableHeaders.replicas') }}
            </th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="svc in nodeServices"
            :key="svc.serviceId"
            class="rowlink"
            tabindex="0"
            role="button"
            :aria-label="t('nodes.detail.openWorkload', { name: svc.name })"
            @click="emit('openWorkload', svc.serviceId)"
            @keydown.enter.prevent="emit('openWorkload', svc.serviceId)"
            @keydown.space.prevent="emit('openWorkload', svc.serviceId)"
          >
            <td
              data-label="Workload"
              class="table-strong"
            >
              {{ svc.name }}
            </td>
            <td
              data-label="Image"
              class="img-cell"
            >
              <span class="mono">{{ svc.imageRef }}</span>
              <span
                v-if="platformByImageRef.get(svc.imageRef)"
                class="platform-sub faint"
              >{{ platformByImageRef.get(svc.imageRef) }}</span>
            </td>
            <td data-label="State">
              <StatusBadge
                :status="(svc.replicasRunning ?? 0) === (svc.replicasDesired ?? 0) ? 'running' : 'failed'"
              />
            </td>
            <td
              data-label="Replicas"
              class="num"
            >
              {{ svc.replicasRunning ?? 0 }} / {{ svc.replicasDesired ?? 0 }}
            </td>
          </tr>
          <tr v-if="!nodeServices.length">
            <td
              colspan="4"
              class="empty-cell"
            >
              {{ t('nodes.detail.noWorkloads') }}
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </Section>
</template>

<style scoped>
.subtle {
  color: var(--fg-subtle);
}

.faint {
  color: var(--fg-faint);
}

.mono {
  font-family: var(--font-mono);
}

.section-count {
  font-size: var(--text-caption);
}

.img-cell {
  font-size: var(--text-caption);
  color: var(--fg-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 240px;
}

.platform-sub {
  display: block;
  font-size: var(--text-micro);
  margin-top: 1px;
}

.empty-cell {
  color: var(--fg-muted);
  text-align: center;
  padding: 20px !important;
}

.table-strong {
  font-weight: var(--weight-semibold);
}
</style>
