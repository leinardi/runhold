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
import { formatRelative } from '@/composables/useTimeFormat'
import { useSession } from '@/composables/useSession'
import { useContainerDetailQueries } from '@/composables/useContainerDetailQueries'
import { useContainerDetailActions } from '@/composables/useContainerDetailActions'
import ContainerDetailHeader from '@/components/detail/ContainerDetailHeader.vue'
import ContainerDetailSections from '@/components/detail/ContainerDetailSections.vue'
import ConfirmDangerDialog from '@/components/ConfirmDangerDialog.vue'
import RuntimeDrawer from '@/components/RuntimeDrawer.vue'

const route = useRoute()
const router = useRouter()
const { t } = useI18n()
const { isAdmin } = useSession()

const containerId = computed(() => route.params['containerId'] as string)

// The page is the wiring: what this container is and who answers for it (queries), what may be done
// to it and what that does (actions), and the header and grid that render both.
const queries = useContainerDetailQueries(containerId)
const {
  container, isPending, parentService, parentWorkloadId, parentWorkloadName,
  agentStatus, isProtected,
} = queries

const actions = useContainerDetailActions(queries, containerId)
const {
  actionStates, showRestartConfirm, showStopConfirm, showRemoveConfirm,
  showRuntime, runtimeTab, showTaskDrawer, taskDrawerId, taskDrawerTitle,
  openRuntime, openTaskDrawer, handleRestart, confirmRestart, handleStop, handleRemove,
  handleCopyId,
} = actions

function openParentWorkload() {
  if (!parentWorkloadId.value) return
  router.push({ name: 'workload-detail', params: { workloadId: parentWorkloadId.value } })
}

// The breadcrumb and the overflow entry both name the Swarm service, which is reached by its own id
// rather than through the workload identity the ownership signal links to.
function openParentService() {
  if (!parentService.value) return
  router.push({ name: 'workload-detail', params: { workloadId: parentService.value.serviceId } })
}

function openNode() {
  if (!container.value?.nodeId) return
  router.push({ name: 'node-detail', params: { nodeId: container.value.nodeId } })
}

// What a stop or a remove takes with it: the workload that will notice, and when this container was
// last started.
const usedBy = computed(() => (parentService.value
  ? [{
      id: parentService.value.serviceId,
      label: parentService.value.name,
      href: `/workloads/${parentService.value.serviceId}`,
    }]
  : null))

const lastSeenUsed = computed(() => (container.value?.startedAt
  ? { timestamp: container.value.startedAt, relative: formatRelative(container.value.startedAt) }
  : null))
</script>

<template>
  <div class="detail-page">
    <!-- Sticky identity + action band -->
    <ContainerDetailHeader
      :container="container ?? null"
      :parent-service="parentService ?? null"
      :pending="isPending"
      :agent-status="agentStatus"
      :actions="actionStates"
      @back="router.push('/containers')"
      @open-parent="openParentService"
      @open-node="openNode"
      @logs="openRuntime('logs')"
      @terminal="openRuntime('terminal')"
      @restart="handleRestart"
      @stop="showStopConfirm = true"
      @inspect="openRuntime('inspect')"
      @copy-id="handleCopyId"
      @remove="showRemoveConfirm = true"
    />

    <div
      v-if="isPending"
      class="skel-page"
    />

    <ContainerDetailSections
      v-else-if="container"
      :container="container"
      :parent-service="parentService ?? null"
      :agent-status="agentStatus"
      :parent-workload-id="parentWorkloadId"
      :parent-workload-name="parentWorkloadName"
      @open-logs="openRuntime('logs')"
      @open-node="openNode"
      @open-parent-workload="openParentWorkload"
      @open-container="id => router.push({ name: 'container-detail', params: { containerId: id } })"
      @open-task="openTaskDrawer"
    />
  </div>

  <ConfirmDangerDialog
    :open="showRestartConfirm"
    :title="t('containers.dialog.restartTitle')"
    :description="t('containers.dialog.restartDescription', { name: container?.name ?? '' })"
    :confirm-label="t('containers.dialog.restartConfirm')"
    :protected="false"
    :what-will-happen="[
      { kind: 'warning', text: t('dialogs.confirm.whatWillHappen.containerRestart.processRestarted') },
      { kind: 'info', text: t('dialogs.confirm.whatWillHappen.containerRestart.auditRecorded') },
    ]"
    @confirm="confirmRestart"
    @cancel="showRestartConfirm = false"
  />

  <ConfirmDangerDialog
    :open="showStopConfirm"
    :title="t('containers.dialog.stopTitle')"
    :description="t('containers.dialog.stopDescription', { name: container?.name ?? '' })"
    :confirm-label="t('containers.dialog.stopConfirm')"
    :protected="false"
    :used-by="usedBy"
    :last-seen-used="lastSeenUsed"
    :what-will-happen="[
      { kind: 'warning', text: t('dialogs.confirm.whatWillHappen.containerStop.processStopped') },
      { kind: 'info', text: t('dialogs.confirm.whatWillHappen.containerStop.auditRecorded') },
    ]"
    @confirm="handleStop"
    @cancel="showStopConfirm = false"
  />

  <ConfirmDangerDialog
    :open="showRemoveConfirm"
    :title="t('containers.dialog.removeTitle')"
    :description="t('containers.dialog.removeDescription', { name: container?.name ?? '' })"
    :confirm-label="t('containers.dialog.removeConfirm')"
    :protected="isProtected"
    :opt-in-label="isProtected && isAdmin ? t('dialogs.confirm.removal.overrideLabel') : undefined"
    :opt-in-description="isProtected && isAdmin ? t('dialogs.confirm.removal.overrideDescription') : undefined"
    :used-by="usedBy"
    :last-seen-used="lastSeenUsed"
    :what-will-happen="[
      { kind: 'destructive', text: t('dialogs.confirm.whatWillHappen.containerRemove.containerRemoved') },
      { kind: 'info', text: t('dialogs.confirm.whatWillHappen.containerRemove.auditRecorded') },
    ]"
    @confirm="handleRemove"
    @cancel="showRemoveConfirm = false"
  />

  <RuntimeDrawer
    v-if="container"
    :open="showRuntime"
    target-type="container"
    :target-id="container.containerId"
    :title="container.name"
    :subtitle="container.imageRef"
    :initial-tab="runtimeTab"
    @close="showRuntime = false"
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
