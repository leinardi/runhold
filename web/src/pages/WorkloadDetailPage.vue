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
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useWorkloadDetailQueries } from '@/composables/useWorkloadDetailQueries'
import { useWorkloadDetailActions } from '@/composables/useWorkloadDetailActions'
import WorkloadDetailHeader from '@/components/detail/WorkloadDetailHeader.vue'
import ContainerWorkloadDetail from '@/components/detail/ContainerWorkloadDetail.vue'
import SwarmWorkloadDetail from '@/components/detail/SwarmWorkloadDetail.vue'
import ConfirmDangerDialog from '@/components/ConfirmDangerDialog.vue'
import DigestRefreshDialog from '@/components/DigestRefreshDialog.vue'
import ComposeRefreshDialog from '@/components/ComposeRefreshDialog.vue'
import RuntimeDrawer from '@/components/RuntimeDrawer.vue'

const route = useRoute()
const router = useRouter()
const { t } = useI18n()

const workloadId = computed(() => route.params['workloadId'] as string)

// The page is the wiring: what this workload is and whether it can be reached (queries), what may
// be done to it and what that does (actions), and which of the two per-kind grids renders it.
const queries = useWorkloadDetailQueries(workloadId)
const {
  identity, containerIdentity, workload, workloadPending, workloadErrored, service,
  confirmedOffline, reachabilityUnknown, isBlocked, inFlight, reachableTaskNodeNames,
} = queries

const actions = useWorkloadDetailActions(queries, workloadId)
const {
  actionStates, blockedReason, isProtected, removeDialogUsedBy, removeDialogLastSeen,
  showRestartConfirm, showRemoveConfirm, showRefreshConfirm, showComposeRefresh,
  showForceRefreshConfirm, showRuntime, runtimeTab, showTaskDrawer, taskDrawerId, taskDrawerTitle,
  instanceRuntime, openRuntime, openInstanceRuntime, openRefreshConfirm, openTaskInstance,
  handleRestart, confirmRestart, handleRemove, handleRefreshDigest, confirmComposeRefresh,
  handleCopyId,
} = actions
</script>

<template>
  <div class="detail-page">
    <!-- Sticky identity + action band -->
    <WorkloadDetailHeader
      :workload="workload ?? null"
      :service="service ?? null"
      :pending="workloadPending"
      :blocked="isBlocked"
      :actions="actionStates"
      @back="router.push('/workloads')"
      @logs="openRuntime('logs')"
      @terminal="openRuntime('terminal')"
      @restart="handleRestart"
      @refresh="openRefreshConfirm"
      @inspect="openRuntime('inspect')"
      @copy-id="handleCopyId"
      @force-refresh="showForceRefreshConfirm = true"
      @remove="showRemoveConfirm = true"
    />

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

    <!-- Swarm service: the sections that only a service has. -->
    <SwarmWorkloadDetail
      v-else-if="service && workload"
      :service="service"
      :workload="workload"
      :blocked="isBlocked"
      :confirmed-offline="confirmedOffline"
      :reachability-unknown="reachabilityUnknown"
      :in-flight="inFlight"
      @open-logs="openRuntime('logs')"
      @open-task="openTaskInstance"
    />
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
.skel-page {
  height: 200px;
  background: var(--surface-2);
  border-radius: var(--radius-lg);
}
</style>
