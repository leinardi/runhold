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
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { Trash2 } from '@lucide/vue'
import ConfirmDialog from '@/components/confirm/ConfirmDialog.vue'
import DetailBackBtn from '@/components/detail/DetailBackBtn.vue'
import DetailMissing from '@/components/detail/DetailMissing.vue'
import NodeDetailHeader from '@/components/detail/NodeDetailHeader.vue'
import NodeSummaryTiles from '@/components/detail/NodeSummaryTiles.vue'
import NodeWorkloadsCard from '@/components/detail/NodeWorkloadsCard.vue'
import NodePrunePreviewCard from '@/components/detail/NodePrunePreviewCard.vue'
import NodeEventsCard from '@/components/detail/NodeEventsCard.vue'
import { useNodeDetailActions } from '@/composables/useNodeDetailActions'
import { useNodeDetailQueries } from '@/composables/useNodeDetailQueries'
import { openRuntimePanel } from '@/composables/useRuntimePanel'
import type { RuntimeTab } from '@/lib/runtimePanelTarget'

const route = useRoute()
const { t } = useI18n()

const nodeId = computed(() => route.params['nodeId'] as string)

const {
  node,
  isPending,
  nodeErrored,
  nodeNotFound,
  isOffline,
  isLeader,
  heartbeatAt,
  agentLogsUnavailable,
  agentLogsReason,
  readingStale,
  pressure,
  diskUsedBytes,
  diskTotalBytes,
  reclaimableBytes,
} = useNodeDetailQueries(nodeId)
useDocumentTitle(() => (nodeNotFound.value ? null : node.value?.hostname))

// "Not found" only for a 404, which also replaces a page already shown: the node is gone. Any other
// failure leaves open whether it still exists, and only blanks a page that has nothing to show.
const missing = computed(() => (nodeNotFound.value
  ? { heading: t('nodes.detail.missing.notFound.heading'), body: t('nodes.detail.missing.notFound.body') }
  : { heading: t('nodes.detail.missing.failed.heading'), body: t('nodes.detail.missing.failed.body') }))

const {
  isAdmin,
  pruneRequested,
  pruneNotAdmin,
  pruneRunning,
  runPruneDisabledReason,
  runPrunePreview,
  openRunPrune,
  confirmRunPrune,
  showRunPruneConfirm,
  openWorkload,
  viewContainers,
  back,
  prunePlan,
  prunePlanAt,
  prunePending,
  prunePlanErrored,
  pruneErrorMsg,
  refetchPrunePlan,
  pruneWhatWillHappen,
} = useNodeDetailActions({ nodeId, node, isOffline })

// This node in the runtime panel. Its logs are its agent's, and whether that agent can serve them is
// read live: an agent going offline while its logs are open takes the tab away.
function openRuntime(tab: RuntimeTab) {
  openRuntimePanel({
    kind: 'runtime',
    targetType: 'node',
    targetId: nodeId.value,
    title: node.value?.hostname ?? nodeId.value,
    subtitle: node.value?.addr ?? nodeId.value.slice(0, 12),
    tab,
    agentId: node.value?.agentId ?? null,
    agentStatus: () => node.value?.agentStatus ?? null,
  })
}
</script>

<template>
  <div class="detail">
    <DetailBackBtn
      :label="t('nodes.detail.back')"
      @click="back"
    />

    <DetailMissing
      v-if="nodeNotFound || (nodeErrored && !node)"
      :heading="missing.heading"
      :body="missing.body"
      :cta-label="t('nodes.detail.missing.cta')"
      cta-to="/nodes"
    />
    <template v-else-if="isPending">
      <div class="title-skel" />
    </template>
    <template v-else-if="node">
      <NodeDetailHeader
        :node="node"
        :is-offline="isOffline"
        :is-leader="isLeader"
        :heartbeat-at="heartbeatAt"
        :pressure="pressure"
        :agent-logs-unavailable="agentLogsUnavailable"
        :agent-logs-reason="agentLogsReason"
        :prune-not-admin="pruneNotAdmin"
        :prune-running="pruneRunning"
        :run-prune-disabled-reason="runPruneDisabledReason"
        @inspect="openRuntime('inspect')"
        @prune-preview="runPrunePreview"
        @run-prune="openRunPrune"
        @view-containers="viewContainers"
        @agent-logs="openRuntime('logs')"
      />

      <NodeSummaryTiles
        :node="node"
        :reading-stale="readingStale"
        :heartbeat-at="heartbeatAt"
        :disk-used-bytes="diskUsedBytes"
        :disk-total-bytes="diskTotalBytes"
        :reclaimable-bytes="reclaimableBytes"
      />

      <div class="detail-grid">
        <div class="left-col">
          <NodeWorkloadsCard
            :node-id="nodeId"
            :container-count="node.containerCount"
            :is-offline="isOffline"
            :last-seen-at="heartbeatAt"
            @open-workload="openWorkload"
          />

          <NodePrunePreviewCard
            :hostname="node.hostname"
            :is-offline="isOffline"
            :prune-requested="pruneRequested"
            :prune-not-admin="pruneNotAdmin"
            :prune-plan="prunePlan"
            :prune-plan-at="prunePlanAt"
            :prune-pending="prunePending"
            :prune-plan-errored="prunePlanErrored"
            :prune-error-msg="pruneErrorMsg"
            @run="runPrunePreview"
            @retry="() => refetchPrunePlan()"
          />
        </div>

        <NodeEventsCard
          :node-id="nodeId"
          :is-offline="isOffline"
          :last-seen-at="heartbeatAt"
        />
      </div>
    </template>
  </div>

  <!-- The blast radius is this node's own dry-run plan, not a category list: what a prune deletes
       here is knowable before it runs. The protect-label override is an opt-in under a No verdict,
       offered only to an admin, who is the only role that can reach the endpoint at all. -->
  <ConfirmDialog
    :open="showRunPruneConfirm"
    kind="danger"
    :icon="Trash2"
    :title="t('nodes.detail.prune.confirm.title', { name: node?.hostname ?? nodeId })"
    :description="t('nodes.detail.prune.confirm.description')"
    :confirm-label="t('nodes.detail.action.runPrune')"
    :preflight="{ willHappen: pruneWhatWillHappen }"
    :override="isAdmin
      ? { label: t('maintenance.dialog.protectOverrideOptInLabel'), detail: t('maintenance.dialog.protectOverrideOptInDescription') }
      : null"
    @confirm="confirmRunPrune"
    @cancel="showRunPruneConfirm = false"
  />
</template>

<style scoped>
.detail {
  display: flex;
  flex-direction: column;
  gap: 20px;
}

.title-skel {
  height: 32px;
  width: 240px;
  background: var(--surface-3);
  border-radius: var(--radius-md);
}

.detail-grid {
  display: grid;
  /* minmax(0, …): a bare 1fr never shrinks below its widest unbreakable content. */
  grid-template-columns: minmax(0, 1fr) 320px;
  gap: var(--space-4);
  align-items: start;
}

@media (max-width: 1024px) {
  .detail-grid {
    grid-template-columns: 1fr;
  }
}

.left-col {
  display: flex;
  flex-direction: column;
  gap: var(--space-4);
}
</style>
