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
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useQuery } from '@tanstack/vue-query'
import { ArrowDownCircle, ChevronRight, RefreshCw } from '@lucide/vue'
import { auditKeys } from '@/api/audit'
import { refreshDigest, refreshWorkloadDigest } from '@/api/mutations'
import { listNodes, nodeKeys } from '@/api/nodes'
import { serviceKeys, type Service } from '@/api/services'
import { listTasks, taskKeys } from '@/api/tasks'
import { workloadKeys, type Workload } from '@/api/workloads'
import { useMutateWithFeedback } from '@/composables/useMutateWithFeedback'
import { hostnamesOf } from '@/composables/useNodeNames'
import type { DigestRefresh } from '@/composables/useDigestRefreshes'
import ComposeRefreshDialog from '@/components/ComposeRefreshDialog.vue'
import DigestRefreshDialog from '@/components/DigestRefreshDialog.vue'

defineProps<{ refreshes: DigestRefresh[]; isAdmin: boolean }>()

const { t } = useI18n()
const mutateWithFeedback = useMutateWithFeedback()

// "project / name", as two projects' "web" are two workloads.
function rowName(row: DigestRefresh): string {
  return row.project
    ? t('dashboard.page.maintenance.digestUpdate.inProject', { project: row.project, name: row.shortName })
    : row.name
}

// Each kind is confirmed through its own dialog: a Swarm refresh names the nodes its rollout
// reaches, a Compose one the exact command it will run on the node that owns the project.
const swarmTarget = ref<Service | null>(null)
const composeTarget = ref<Workload | null>(null)
const refreshingIds = ref(new Set<string>())

const { data: nodesData } = useQuery({
  queryKey: nodeKeys.list(),
  queryFn: ({ signal }) => listNodes({}, signal),
})

const { data: tasksData } = useQuery({
  queryKey: computed(() => taskKeys.list({ serviceId: swarmTarget.value?.serviceId, limit: 500 })),
  queryFn: ({ signal }) => listTasks({ serviceId: swarmTarget.value?.serviceId, limit: 500 }, signal),
  enabled: computed(() => !!swarmTarget.value),
})

const swarmTargetNodeNames = computed(() => {
  if (!swarmTarget.value) return []
  const nodeIds = (tasksData.value?.items ?? [])
    .filter(task => task.serviceId === swarmTarget.value?.serviceId && task.desiredState === 'running')
    .map(task => task.nodeId)
    .filter((nodeId): nodeId is string => !!nodeId)

  return hostnamesOf(nodesData.value ?? [], [...new Set(nodeIds)])
})

function confirmTarget(row: DigestRefresh) {
  if (row.kind === 'swarm') swarmTarget.value = row.service
  else composeTarget.value = row.workload
}

// Two operations behind one label: a Swarm refresh re-resolves the tag into the service spec Docker
// then rolls out; a Compose one runs the pinned plugin on the node that owns the project, and its id
// resolves on no service endpoint at all.
async function refresh(id: string, name: string, run: () => Promise<unknown>) {
  swarmTarget.value = null
  composeTarget.value = null
  refreshingIds.value = new Set(refreshingIds.value).add(id)
  await mutateWithFeedback({
    run,
    success: () => t('toast.workload.digestRefresh.success', { name }),
    successOptions: { actionLabel: t('common.action.viewInActivity'), actionTo: '/activity' },
    invalidate: () => [serviceKeys.all, workloadKeys.all, auditKeys.all],
    errorFallback: () => t('toast.workload.digestRefresh.failed', { name }),
  })
  const next = new Set(refreshingIds.value)
  next.delete(id)
  refreshingIds.value = next
}

function confirmSwarm() {
  const service = swarmTarget.value
  if (service) void refresh(service.serviceId, service.name, () => refreshDigest(service.serviceId))
}

function confirmCompose() {
  const workload = composeTarget.value
  if (workload) void refresh(workload.id, workload.name, () => refreshWorkloadDigest(workload.id))
}
</script>

<template>
  <div
    v-for="row in refreshes"
    :key="`digest-${row.id}`"
    class="maint-opp"
  >
    <span class="mo-ic mo-ic--update">
      <ArrowDownCircle
        :size="16"
        :stroke-width="1.75"
      />
    </span>
    <span class="mo-main">
      <span class="mo-main__nm">{{ t('dashboard.page.maintenance.digestUpdate.name', { name: rowName(row) }) }}</span>
      <span class="mo-main__dt">{{ t('dashboard.page.maintenance.digestUpdate.description') }}</span>
    </span>
    <button
      v-if="isAdmin"
      class="mo-btn mo-btn--primary"
      :disabled="refreshingIds.has(row.id)"
      @click="confirmTarget(row)"
    >
      <RefreshCw
        :size="14"
        :stroke-width="1.75"
      />
      {{ t('dashboard.page.maintenance.digestUpdate.action') }}
    </button>
    <RouterLink
      v-else
      :to="`/workloads/${row.id}`"
      class="mo-btn"
    >
      {{ t('dashboard.page.maintenance.digestUpdate.viewAction') }}
      <ChevronRight
        :size="14"
        :stroke-width="1.75"
      />
    </RouterLink>
  </div>

  <DigestRefreshDialog
    :open="!!swarmTarget"
    :service="swarmTarget"
    :node-names="swarmTargetNodeNames"
    @confirm="confirmSwarm"
    @cancel="swarmTarget = null"
  />
  <ComposeRefreshDialog
    :open="!!composeTarget"
    :workload="composeTarget"
    @confirm="confirmCompose"
    @cancel="composeTarget = null"
  />
</template>

<style scoped src="./maintenanceOpportunity.css"></style>
