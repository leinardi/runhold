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
import { useDocumentTitle } from '@/router/documentTitle'
import { useRoute, useRouter } from 'vue-router'
import { returnToList } from '@/router/listReturn'
import { useI18n } from 'vue-i18n'
import { useWorkloadDetailQueries } from '@/composables/useWorkloadDetailQueries'
import { useWorkloadDetailActions } from '@/composables/useWorkloadDetailActions'
import WorkloadDetailHeader from '@/components/detail/WorkloadDetailHeader.vue'
import ContainerWorkloadDetail from '@/components/detail/ContainerWorkloadDetail.vue'
import SwarmWorkloadDetail from '@/components/detail/SwarmWorkloadDetail.vue'
import { RotateCw } from '@lucide/vue'
import DetailMissing from '@/components/detail/DetailMissing.vue'
import ConfirmDialog from '@/components/confirm/ConfirmDialog.vue'
import ServiceRemoveDialog from '@/components/confirm/ServiceRemoveDialog.vue'
import DigestRefreshDialog from '@/components/DigestRefreshDialog.vue'
import ComposeRefreshDialog from '@/components/ComposeRefreshDialog.vue'

const route = useRoute()
const router = useRouter()
const { t } = useI18n()

const workloadId = computed(() => route.params['workloadId'] as string)

// The page is the wiring: what this workload is and whether it can be reached (queries), what may
// be done to it and what that does (actions), and which of the two per-kind grids renders it.
const queries = useWorkloadDetailQueries(workloadId)
const {
  identity, containerIdentity, workload, workloadPending, workloadErrored, workloadNotFound, service,
  confirmedOffline, reachabilityUnknown, isBlocked, reachableTaskNodeNames,
} = queries

// A 404 on a refetch leaves the last workload in the cache: the header and dialogs must not keep
// offering actions on a workload that is gone.
const shownWorkload = computed(() => (workloadNotFound.value ? null : workload.value ?? null))
const shownService = computed(() => (workloadNotFound.value ? null : service.value ?? null))
useDocumentTitle(() => shownWorkload.value?.name)

const actions = useWorkloadDetailActions(queries, workloadId)
const {
  actionStates, blockedReason, isProtected, offersRemoveOverride, removeTaskCount, removeLastSeen,
  showRestartConfirm, showRemoveConfirm, showRefreshConfirm, showComposeRefresh,
  showForceRefreshConfirm, openRuntime, openInstanceRuntime, openRefreshConfirm, openTaskInstance,
  confirmRestart, handleRemove, handleRefreshDigest, confirmComposeRefresh, handleCopyName,
  instanceRequest, restartWorkload, removeWorkload, stopWorkload,
} = actions

// "Not found" is said only when it is known: a malformed link names nothing, a 404 is a workload
// that is gone, and any other failure leaves open whether it exists at all.
const missing = computed(() => {
  if (!identity.value) return { heading: t('workloads.detail.missing.malformed.heading'), body: t('workloads.detail.missing.malformed.body') }
  if (workloadNotFound.value) return { heading: t('workloads.detail.missing.notFound.heading'), body: t('workloads.detail.missing.notFound.body') }

  return { heading: t('workloads.detail.missing.failed.heading'), body: t('workloads.detail.missing.failed.body') }
})
</script>

<template>
  <div class="detail-page">
    <!-- Sticky identity + action band -->
    <WorkloadDetailHeader
      :workload="shownWorkload"
      :service="shownService"
      :pending="workloadPending"
      :blocked="isBlocked"
      :actions="actionStates"
      @back="returnToList(router, 'workloads', '/workloads')"
      @logs="openRuntime('logs')"
      @terminal="openRuntime('terminal')"
      @restart="restartWorkload"
      @refresh="openRefreshConfirm"
      @inspect="openRuntime('inspect')"
      @copy-name="handleCopyName"
      @force-refresh="showForceRefreshConfirm = true"
      @remove="removeWorkload"
      @stop="stopWorkload"
    />

    <!-- An id that does not decode, or one no workload answers to any more. Checked before the
         loading state: a malformed id never starts a request, so its query stays "pending" forever
         and would leave a skeleton spinning at a page that is never going to load. -->
    <DetailMissing
      v-if="!identity || workloadErrored"
      :heading="missing.heading"
      :body="missing.body"
      :cta-label="t('workloads.detail.missing.cta')"
      cta-to="/workloads"
    />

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
      :refresh="actionStates.refresh"
      :instance-request="instanceRequest"
      @open-runtime="openInstanceRuntime"
      @refresh="openRefreshConfirm"
    />

    <!-- Swarm service: the sections that only a service has. -->
    <SwarmWorkloadDetail
      v-else-if="service && workload"
      :service="service"
      :workload="workload"
      :blocked="isBlocked"
      :confirmed-offline="confirmedOffline"
      :reachability-unknown="reachabilityUnknown"
      :refresh="actionStates.refresh"
      @open-logs="openRuntime('logs')"
      @refresh="openRefreshConfirm"
      @open-task="openTaskInstance"
    />
  </div>

  <ConfirmDialog
    :open="showRestartConfirm"
    kind="primary"
    :icon="RotateCw"
    :title="t('workloads.dialog.restart.title', { name: service?.name ?? '' })"
    :description="t('workloads.dialog.restart.body')"
    :confirm-label="t('workloads.dialog.restart.confirm')"
    scope="swarm"
    @confirm="confirmRestart"
    @cancel="showRestartConfirm = false"
  />

  <ComposeRefreshDialog
    :open="showComposeRefresh"
    :workload="shownWorkload"
    @confirm="confirmComposeRefresh"
    @cancel="showComposeRefresh = false"
  />

  <DigestRefreshDialog
    :open="showRefreshConfirm"
    :service="shownService"
    :node-names="reachableTaskNodeNames"
    @confirm="handleRefreshDigest(false)"
    @cancel="showRefreshConfirm = false"
  />

  <DigestRefreshDialog
    :open="showForceRefreshConfirm"
    :service="shownService"
    :node-names="reachableTaskNodeNames"
    force
    @confirm="handleRefreshDigest(true)"
    @cancel="showForceRefreshConfirm = false"
  />

  <ServiceRemoveDialog
    :open="showRemoveConfirm"
    :name="service?.name ?? ''"
    :task-count="removeTaskCount"
    :nodes="workload?.nodes ?? []"
    :last-seen="removeLastSeen"
    :in-stack="!!service?.stackName"
    :protected="isProtected"
    :can-override="offersRemoveOverride"
    @confirm="handleRemove"
    @cancel="showRemoveConfirm = false"
  />
</template>

<style scoped>
.skel-page {
  height: 200px;
  background: var(--surface-2);
  border-radius: var(--radius-lg);
}
</style>
