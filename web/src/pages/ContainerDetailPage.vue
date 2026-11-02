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
import { useI18n } from 'vue-i18n'
import { returnToList } from '@/router/listReturn'
import { useSession } from '@/composables/useSession'
import { useContainerDetailQueries } from '@/composables/useContainerDetailQueries'
import { useContainerDetailActions } from '@/composables/useContainerDetailActions'
import ContainerDetailHeader from '@/components/detail/ContainerDetailHeader.vue'
import ContainerDetailSections from '@/components/detail/ContainerDetailSections.vue'
import DetailMissing from '@/components/detail/DetailMissing.vue'
import ContainerActionDialog, { type ContainerAction } from '@/components/confirm/ContainerActionDialog.vue'

const route = useRoute()
const router = useRouter()
const { isAdmin } = useSession()
const { t } = useI18n()

const containerId = computed(() => route.params['containerId'] as string)

// The page is the wiring: what this container is and who answers for it (queries), what may be done
// to it and what that does (actions), and the header and grid that render both.
const queries = useContainerDetailQueries(containerId)
const {
  container, isPending, containerErrored, containerNotFound, parentService, parentWorkloadId, parentWorkloadName, parentWorkloadProject,
  agentStatus, nodeName, isProtected,
} = queries

// "Not found" only for a 404, which also replaces a page already shown: the container is gone.
// Any other failure leaves open whether it still exists, and only blanks a page with nothing to
// show.
const missing = computed(() => (containerNotFound.value
  ? { heading: t('containers.detail.missing.notFound.heading'), body: t('containers.detail.missing.notFound.body') }
  : { heading: t('containers.detail.missing.failed.heading'), body: t('containers.detail.missing.failed.body') }))

// A 404 on a refetch leaves the last container in the cache: the header and dialog must not keep
// offering actions on a container that is gone.
const shown = computed(() => (containerNotFound.value ? null : container.value ?? null))
useDocumentTitle(() => shown.value?.name)

const actions = useContainerDetailActions(queries, containerId)
const {
  actionStates, showRestartConfirm, showStopConfirm, showRemoveConfirm,
  openRuntime, openTaskDrawer, confirmRestart, handleStop, handleRemove,
  handleCopyId,
} = actions

function openParentWorkload() {
  if (!parentWorkloadId.value) return
  router.push({ name: 'workload-detail', params: { workloadId: parentWorkloadId.value } })
}

// The breadcrumb and the overflow entry reach the same workload the ownership signal links to, so a
// Compose container has a way back as a Swarm task does. A container that is gone has no parent.
const parentWorkload = computed(() =>
  shown.value && parentWorkloadId.value && parentWorkloadName.value
    ? { name: parentWorkloadName.value, project: parentWorkloadProject.value }
    : null,
)

function openNode() {
  if (!container.value?.nodeId) return
  router.push({ name: 'node-detail', params: { nodeId: container.value.nodeId } })
}

// One dialog for the three confirmations, worded by whichever is open; at most one ever is.
const pendingAction = computed<ContainerAction>(() => {
  if (showStopConfirm.value) return 'stop'

  return showRemoveConfirm.value ? 'remove' : 'restart'
})
const confirmOpen = computed(() => showRestartConfirm.value || showStopConfirm.value || showRemoveConfirm.value)

function closeConfirm() {
  showRestartConfirm.value = false
  showStopConfirm.value = false
  showRemoveConfirm.value = false
}

async function onConfirm(overridden: boolean) {
  if (pendingAction.value === 'stop') await handleStop()
  else if (pendingAction.value === 'remove') await handleRemove(overridden)
  else await confirmRestart()
}
</script>

<template>
  <div class="detail-page">
    <!-- Sticky identity + action band -->
    <ContainerDetailHeader
      :container="shown"
      :parent-workload="parentWorkload"
      :pending="isPending"
      :agent-status="agentStatus"
      :actions="actionStates"
      @back="returnToList(router, 'containers', '/containers')"
      @open-parent="openParentWorkload"
      @open-node="openNode"
      @logs="openRuntime('logs')"
      @terminal="openRuntime('terminal')"
      @restart="showRestartConfirm = true"
      @stop="showStopConfirm = true"
      @inspect="openRuntime('inspect')"
      @copy-id="handleCopyId"
      @remove="showRemoveConfirm = true"
    />

    <DetailMissing
      v-if="containerNotFound || (containerErrored && !container)"
      :heading="missing.heading"
      :body="missing.body"
      :cta-label="t('containers.detail.missing.cta')"
      cta-to="/containers"
    />

    <div
      v-else-if="isPending"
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

  <ContainerActionDialog
    :open="confirmOpen"
    :action="pendingAction"
    :container="shown"
    :workload-name="parentWorkloadName"
    :node-name="nodeName"
    :protected="isProtected"
    :can-override="isAdmin"
    @confirm="onConfirm"
    @cancel="closeConfirm"
  />
</template>

<style scoped>
.skel-page {
  height: 200px;
  background: var(--surface-2);
  border-radius: var(--radius-lg);
}
</style>
