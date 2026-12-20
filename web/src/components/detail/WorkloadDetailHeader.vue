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
import { MENU_COLLISION_PADDING } from '@/lib/menu'
import { useI18n } from 'vue-i18n'
import {
  Copy,
  FileJson,
  RefreshCw,
  RotateCcw,
  ScrollText,
  Square,
  SquareTerminal,
  Trash2,
} from '@lucide/vue'
import type { Service } from '@/api/services'
import type { Workload } from '@/api/workloads'
import type { WorkloadActionStates } from '@/composables/useWorkloadActionReasons'
import ActionBtn from '@/components/detail/ActionBtn.vue'
import DetailActionBar from '@/components/detail/DetailActionBar.vue'
import DetailBackBtn from '@/components/detail/DetailBackBtn.vue'
import DetailMoreBtn from '@/components/detail/DetailMoreBtn.vue'
import StatusBadge from '@/components/StatusBadge.vue'
import ConditionBadge from '@/components/ConditionBadge.vue'
import UpdateBadge from '@/components/UpdateBadge.vue'
import TypeChip from '@/components/TypeChip.vue'
import StaleMarker from '@/components/StaleMarker.vue'
import DropdownMenu from '@/components/ui/dropdown-menu/DropdownMenu.vue'
import DetailMoreMenuContent from '@/components/detail/DetailMoreMenuContent.vue'
import DropdownMenuItem from '@/components/ui/dropdown-menu/DropdownMenuItem.vue'
import DropdownMenuSeparator from '@/components/ui/dropdown-menu/DropdownMenuSeparator.vue'
import { workloadBadgeStatus } from '@/lib/workloadStatus'
import HealthPill from '@/components/HealthPill.vue'
import { workloadImageLabel } from '@/lib/mixedImages'
import { cardReplicasLabel } from '@/lib/workloadReplicas'

const props = defineProps<{
  /** The projection, which answers for all three workload kinds. Null until it arrives. */
  workload: Workload | null
  /** The Swarm service, for the last-seen stamp only. Null for the two container-backed kinds. */
  service: Service | null
  /** The projection has not arrived yet, so the title is a skeleton rather than absent. */
  pending: boolean
  /** Runtime actions are unavailable; drives the stale marker next to the status badges. */
  blocked: boolean
  actions: WorkloadActionStates
}>()

const emit = defineEmits<{
  back: []
  logs: []
  terminal: []
  restart: []
  refresh: []
  inspect: []
  copyName: []
  forceRefresh: []
  remove: []
  stop: []
}>()

const { t } = useI18n()

// An offline agent is already said twice — the stale marker here and the banner below the header —
// so its condition badge would be a third.
const headerFlags = computed(() =>
  (props.workload?.flags ?? []).filter((flag) => !(flag === 'agent-offline' && props.blocked)),
)

// A Swarm job's completions read here too, as on its card and in Placement (QA-160).
const replicaText = computed(() => {
  const workload = props.workload
  if (workload?.jobProgress) return cardReplicasLabel(workload, t)
  return `${workload?.replicasRunning ?? 0}/${workload?.replicasDesired ?? 0}`
})

const imageLabel = computed(() => (props.workload ? workloadImageLabel(props.workload, t) : ''))
</script>

<template>
  <div class="detail-band">
    <DetailBackBtn
      class="back-btn"
      :label="t('workloads.detail.back')"
      @click="emit('back')"
    />
    <div class="detail-head">
      <!-- The header reads the projection, which answers for all three kinds. The Swarm sections
           below still read the service, which only a Swarm workload has. -->
      <div
        v-if="workload"
        class="dh-main"
      >
        <h1>
          {{ workload.name }}
          <TypeChip
            :workload-type="workload.type"
            size="lg"
          />
        </h1>
        <div class="wl-substatus">
          <StatusBadge :status="workloadBadgeStatus(workload)" />
          <HealthPill :health="workload.health" />
          <span class="sep">·</span>
          <span class="mono">{{ replicaText }}</span>
          <span class="sep">·</span>
          <span class="mono img">{{ imageLabel }}</span>
          <UpdateBadge
            :update-status="workload.updateState ?? undefined"
            :decision="workload.updateDecision ?? undefined"
            :reason="workload.updateReason ?? undefined"
          />
          <ConditionBadge
            v-for="flag in headerFlags"
            :key="flag"
            :type="flag"
          />
          <StaleMarker
            :last-seen-at="service?.collectedAt"
            :stale="blocked"
          />
        </div>
        <!-- The runhold.description label, verbatim. It sits in the header rather than in a KV row
             because it is the one field that says what this workload is for, and reads as prose
             next to the name it describes. Read-only: the declaration owns it. -->
        <p
          v-if="workload.description"
          class="wl-description"
        >
          {{ workload.description }}
        </p>
      </div>
      <div
        v-else-if="pending"
        class="title-skel"
      />

      <DetailActionBar
        v-if="workload"
        :label="t('workloads.detail.actionsAriaLabel', { name: workload.name })"
      >
        <!-- Repeated as the action the mobile bar keeps visible: reading logs changes nothing,
             which is the property a button pinned above the thumb needs. -->
        <template #primary>
          <ActionBtn
            :icon="ScrollText"
            :label="t('workloads.detail.action.logs')"
            :disabled="actions.logs.disabled"
            :reason="actions.logs.reason"
            @click="emit('logs')"
          />
        </template>

        <!-- Logs and Terminal open their refusals rightward: at 1024 px the row wraps to the page's
             left edge, where a centred tip ran under the sidebar (QA-204). -->
        <span class="detail-actionbar__wide-copy">
          <ActionBtn
            :icon="ScrollText"
            :label="t('workloads.detail.action.logs')"
            :disabled="actions.logs.disabled"
            :reason="actions.logs.reason"
            tip-start
            @click="emit('logs')"
          />
        </span>
        <ActionBtn
          :icon="SquareTerminal"
          :label="t('workloads.detail.action.terminal')"
          :disabled="actions.terminal.disabled"
          :reason="actions.terminal.reason"
          tip-start
          @click="emit('terminal')"
        />
        <ActionBtn
          :icon="RotateCcw"
          :label="t('workloads.detail.action.restart')"
          :disabled="actions.restart.disabled"
          :reason="actions.restart.reason"
          @click="emit('restart')"
        />
        <ActionBtn
          :icon="RefreshCw"
          :label="t('workloads.detail.action.refreshDigest')"
          primary
          :disabled="actions.refresh.disabled"
          :reason="actions.refresh.reason"
          tip-end
          @click="emit('refresh')"
        />
        <ActionBtn
          :icon="FileJson"
          :label="t('workloads.detail.action.inspect')"
          :disabled="actions.inspect.disabled"
          :reason="actions.inspect.reason"
          tip-end
          @click="emit('inspect')"
        />
        <DropdownMenu>
          <DetailMoreBtn :label="t('workloads.detail.action.moreActions', { name: workload.name })" />
          <DetailMoreMenuContent :collision-padding="MENU_COLLISION_PADDING">
            <DropdownMenuItem @click="emit('copyName')">
              <Copy :size="15" /> {{ workload.type === 'standalone' ? t('workloads.detail.action.copyContainerName') : t('workloads.detail.action.copyServiceName') }}
            </DropdownMenuItem>
            <DropdownMenuItem
              v-if="actions.forceRefreshOffered"
              :disabled="actions.forceRefresh.disabled"
              @click="emit('forceRefresh')"
            >
              <RefreshCw :size="15" /> {{ t('workloads.detail.action.forceRefresh') }}
              <span
                v-if="actions.forceRefresh.disabled && actions.forceRefresh.reason"
                class="ovf-hint"
              >{{ actions.forceRefresh.reason }}</span>
            </DropdownMenuItem>
            <!-- A container can be stopped; a Swarm service has no stopped state to put it in. -->
            <DropdownMenuItem
              v-if="actions.stopOffered"
              :disabled="actions.stop.disabled"
              @click="emit('stop')"
            >
              <Square :size="15" /> {{ t('workloads.detail.action.stop') }}
              <span
                v-if="actions.stop.disabled && actions.stop.reason"
                class="ovf-hint"
              >{{ actions.stop.reason }}</span>
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem
              class="item-danger"
              :disabled="actions.remove.disabled"
              @click="emit('remove')"
            >
              <Trash2 :size="15" /> {{ t('workloads.detail.action.remove') }}
              <span
                v-if="actions.remove.disabled && actions.remove.reason"
                class="ovf-hint"
              >{{ actions.remove.reason }}</span>
            </DropdownMenuItem>
          </DetailMoreMenuContent>
        </DropdownMenu>
      </DetailActionBar>
    </div>
  </div>
</template>

<style scoped>
.back-btn {
  margin-bottom: var(--space-2);
}

.title-skel {
  height: 32px;
  width: 240px;
  background: var(--surface-3);
  border-radius: var(--radius-md);
}

.wl-description {
  margin-top: var(--space-1);
  font-size: var(--text-sm);
  color: var(--fg-muted);
  /* The label is free prose an operator wrote, so it wraps rather than being clipped: a
     description cut off mid-sentence is worse than one that costs a line. */
  max-width: 72ch;
}

.sep {
  color: var(--fg-faint);
}

.mono {
  font-family: var(--font-mono);
}

.img {
  font-size: var(--text-caption);
  max-width: 240px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.item-danger {
  color: var(--danger-fg);
}

.item-danger:hover {
  background: var(--danger-bg);
}
</style>
