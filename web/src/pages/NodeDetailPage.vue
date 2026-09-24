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
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { ChevronLeft } from '@lucide/vue'
import ConfirmDangerDialog from '@/components/ConfirmDangerDialog.vue'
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
  isOffline,
  isLeader,
  agentLogsUnavailable,
  agentLogsReason,
  readingStale,
  pressure,
  diskUsedBytes,
  diskTotalBytes,
  reclaimableBytes,
} = useNodeDetailQueries(nodeId)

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
    <button
      class="back-btn"
      @click="back"
    >
      <ChevronLeft
        :size="15"
        :stroke-width="1.75"
      />
      {{ t('nodes.detail.back') }}
    </button>

    <template v-if="isPending">
      <div class="title-skel" />
    </template>
    <template v-else-if="node">
      <NodeDetailHeader
        :node="node"
        :is-offline="isOffline"
        :is-leader="isLeader"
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
        :disk-used-bytes="diskUsedBytes"
        :disk-total-bytes="diskTotalBytes"
        :reclaimable-bytes="reclaimableBytes"
      />

      <div class="detail-grid">
        <div class="left-col">
          <NodeWorkloadsCard
            :node-id="nodeId"
            :container-count="node.containerCount"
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
          :last-seen-at="node.lastSeenAt"
        />
      </div>
    </template>
  </div>

  <!-- The blast radius is this node's own dry-run plan, not a category list: what a prune deletes
       here is knowable before it runs. The protect-label override is an explicit opt-in and only
       offered to an admin, who is the only role that can reach the endpoint at all. -->
  <ConfirmDangerDialog
    :open="showRunPruneConfirm"
    :title="t('nodes.detail.prune.confirm.title', { name: node?.hostname ?? nodeId })"
    :description="t('nodes.detail.prune.confirm.description')"
    :confirm-label="t('nodes.detail.action.runPrune')"
    scope="node"
    :scope-node="node?.hostname ?? nodeId"
    :what-will-happen="pruneWhatWillHappen"
    :opt-in-label="isAdmin ? t('maintenance.dialog.protectOverrideOptInLabel') : undefined"
    :opt-in-description="isAdmin ? t('maintenance.dialog.protectOverrideOptInDescription') : undefined"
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

.back-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 13px;
  color: var(--fg-muted);
  background: none;
  border: none;
  padding: 0;
  cursor: pointer;
}

.back-btn:hover {
  color: var(--fg);
}

.title-skel {
  height: 32px;
  width: 240px;
  background: var(--surface-3);
  border-radius: var(--radius-md);
}

.detail-grid {
  display: grid;
  grid-template-columns: 1fr 320px;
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
