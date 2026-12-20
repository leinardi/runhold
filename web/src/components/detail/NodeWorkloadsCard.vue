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
import { listWorkloads, workloadKeys, type Workload } from '@/api/workloads'
import { imageKeys, listImages } from '@/api/images'
import { baseRef } from '@/lib/imageRef'
import { workloadBadgeStatus } from '@/lib/workloadStatus'
import Section from '@/components/detail/Section.vue'
import StaleMarker from '@/components/StaleMarker.vue'
import StatusBadge from '@/components/StatusBadge.vue'
import { workloadImageLabel } from '@/lib/mixedImages'

const props = defineProps<{
  nodeId: string
  /** From the node projection — the container count the card header reports beside the workloads. */
  containerCount: number | null | undefined
  /** The node's agent is offline, so every state below is its last report, not the present. */
  isOffline: boolean
  lastSeenAt: string | null | undefined
}>()

const emit = defineEmits<{ openWorkload: [workloadId: string] }>()

const { t } = useI18n()

// The API's page ceiling. The header counts the server's total, so a node running more than this
// says so rather than reporting the page as the node.
const WORKLOAD_LIMIT = 500

// Every kind of workload with an instance here — Swarm services, Compose services, standalone
// containers — filtered by the server, which knows each workload's nodes by ID.
const params = computed(() => ({ node: props.nodeId, sort: 'name' as const, limit: WORKLOAD_LIMIT }))
const { data: workloadsData } = useQuery({
  queryKey: computed(() => workloadKeys.list(params.value)),
  queryFn: ({ signal }) => listWorkloads(params.value, signal),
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
    if (match?.platform) result.set(baseRef(img.imageRef), match.platform)
  }

  return result
})

// An Images row is named by base reference; a workload carries the reference it declares.
function platformOf(imageRef: string): string | undefined {
  return platformByImageRef.value.get(baseRef(imageRef))
}

// Sorted by the qualified name the cell shows, not by the bare one: the server's
// name sort reads the bare service name, which scatters a Compose project's services (QA-185).
const nodeWorkloads = computed(() =>
  [...(workloadsData.value?.items ?? [])].sort((left, right) => qualifiedName(left).localeCompare(qualifiedName(right))),
)

function imageLabel(workload: Workload): string {
  return workloadImageLabel(workload, t)
}

const countLabel = computed(() => {
  const workloads = workloadsData.value?.total ?? 0
  const containers = props.containerCount

  return [
    t('nodes.detail.card.workloadCount', { n: workloads }, workloads),
    containers == null
      ? t('nodes.detail.card.containerCountUnknown')
      : t('nodes.detail.card.containerCount', { n: containers }, containers),
  ].join(' · ')
})

// What a screen reader hears for the row: the project with a Compose service, as the cell shows it.
function qualifiedName(workload: Workload): string {
  return workload.type === 'compose' && workload.project ? `${workload.project}/${workload.name}` : workload.name
}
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
      <span class="subtle section-count">{{ countLabel }}</span>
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
            v-for="workload in nodeWorkloads"
            :key="workload.id"
            class="rowlink"
            tabindex="0"
            role="button"
            :aria-label="t('nodes.detail.openWorkload', { name: qualifiedName(workload) })"
            @click="emit('openWorkload', workload.id)"
            @keydown.enter.prevent="emit('openWorkload', workload.id)"
            @keydown.space.prevent="emit('openWorkload', workload.id)"
          >
            <td
              :data-label="t('nodes.detail.tableHeaders.workload')"
              class="table-strong"
            >
              <!-- A Compose service's name is only unique in its project (QA-93): the project leads,
                   recessive, as on the Workloads card. -->
              <span
                v-if="workload.type === 'compose' && workload.project"
                class="proj"
              >{{ workload.project }}<span
                class="psep"
                aria-hidden="true"
              >/</span></span>{{ workload.name }}
            </td>
            <td
              :data-label="t('nodes.detail.tableHeaders.image')"
              class="img"
            >
              {{ imageLabel(workload) }}
              <span
                v-if="platformOf(workload.imageRef)"
                class="platform-sub faint"
              >{{ platformOf(workload.imageRef) }}</span>
            </td>
            <td :data-label="t('nodes.detail.tableHeaders.state')">
              <span class="state-cell">
                <StatusBadge :status="workloadBadgeStatus(workload)" />
                <StaleMarker
                  v-if="isOffline"
                  stale
                  :last-seen-at="lastSeenAt"
                />
              </span>
            </td>
            <td
              :data-label="t('nodes.detail.tableHeaders.replicas')"
              class="num"
            >
              {{ workload.replicasRunning ?? 0 }} / {{ workload.replicasDesired ?? 0 }}
            </td>
          </tr>
          <tr v-if="!nodeWorkloads.length">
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

/* WorkloadCard.vue's .proj/.psep, inline in a table cell. */
.proj {
  color: var(--fg-subtle);
  font-weight: var(--weight-regular);
}

.psep {
  color: var(--fg-faint);
  margin-inline: var(--space-1);
}

.faint {
  color: var(--fg-faint);
}

.section-count {
  font-size: var(--text-caption);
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

.state-cell {
  display: inline-flex;
  align-items: center;
  gap: var(--space-2);
}

.table-strong {
  font-weight: var(--weight-semibold);
}

/* A digest reference has no space to break at; unwrapped, it widens the page past the viewport and
   pushes Recent node events off-screen. */
td.img {
  overflow-wrap: anywhere;
}
</style>
