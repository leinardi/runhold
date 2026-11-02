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
import { useI18n } from 'vue-i18n'
import { RotateCw, Search, WifiOff } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import type { NodePrunePlan } from '@/api/maintenance'
import { usePruneCopy } from '@/composables/usePruneCopy'
import { targetResultToOutcome } from '@/lib/maintenanceOutcome'
import { formatDateTime } from '@/composables/useTimeFormat'
import { formatBytes, totalReclaimed } from '@/lib/pruneFormat'
import ActionBtn from '@/components/detail/ActionBtn.vue'
import Section from '@/components/detail/Section.vue'
import PrunePlanCategories from '@/components/maintenance/PrunePlanCategories.vue'
import RunOutcome from '@/components/maintenance/RunOutcome.vue'

defineProps<{
  hostname: string
  isOffline: boolean
  /** False until something has asked the agent for a dry run — the card's own button, the action
   * bar, or a ?preview=prune link. */
  pruneRequested: boolean
  pruneNotAdmin: boolean
  prunePlan: NodePrunePlan | undefined
  prunePlanAt: number | null
  prunePending: boolean
  prunePlanErrored: boolean
  pruneErrorMsg: string
}>()

const emit = defineEmits<{
  run: []
  retry: []
}>()

const { t } = useI18n()
const { prunePolicyNote } = usePruneCopy()

// The footer's figure (QA-91): what the dry run would reclaim, without volumes unless this node's
// policy prunes them. A total that counted them under a footer saying volumes are kept read as a
// promise the run would not keep.
function reclaimable(plan: NodePrunePlan): string {
  if (plan.prunePolicy?.volumes) {
    return t('nodes.detail.pruneReclaimable.volumesIncluded', { size: formatBytes(totalReclaimed(plan.prune ?? {})) })
  }

  return t('nodes.detail.pruneReclaimable.volumesExcluded', { size: formatBytes(totalReclaimed({ ...plan.prune, volumes: undefined })) })
}
</script>

<template>
  <Section
    :title="t('nodes.detail.card.prunePreview')"
    :pad="false"
  >
    <template #icon>
      <Search
        :size="16"
        :stroke-width="1.75"
      />
    </template>
    <div
      v-if="isOffline"
      class="card-b"
    >
      <div class="subtle prune-note prune-note--inline">
        <WifiOff
          :size="15"
          :stroke-width="1.75"
        />
        {{ t('nodes.detail.pruneOffline', { hostname }) }}
      </div>
    </div>
    <!-- Not run: nothing has asked the agent yet. The button stays visible to a viewer so the
         card says what it would do, and is disabled with the reason. -->
    <div
      v-else-if="!pruneRequested"
      class="card-b"
    >
      <div class="subtle prune-note">
        {{ t('nodes.detail.pruneNotRun', { hostname }) }}
      </div>
      <div class="prune-cta">
        <ActionBtn
          :icon="Search"
          :label="t('nodes.detail.action.runPrunePreview')"
          :disabled="pruneNotAdmin"
          :reason="t('nodes.detail.pruneAdminOnly')"
          @click="emit('run')"
        />
        <span
          v-if="pruneNotAdmin"
          class="subtle prune-cta-note"
        >{{ t('nodes.detail.pruneAdminOnly') }}</span>
      </div>
    </div>
    <div
      v-else
      class="card-b"
    >
      <div
        v-if="prunePending"
        class="prune-empty"
      >
        {{ t('nodes.detail.prunePending') }}
      </div>
      <div
        v-else-if="prunePlanErrored"
        class="prune-error"
      >
        <span>{{ pruneErrorMsg }}</span>
        <Button
          variant="secondary"
          size="sm"
          @click="emit('retry')"
        >
          <RotateCw :size="13" />
          {{ t('nodes.detail.action.pruneRetry') }}
        </Button>
      </div>
      <template v-else-if="prunePlan">
        <!-- A dry run is a query, so its result carries the time it was taken: a reclaimable
             figure with no timestamp cannot be judged stale. -->
        <div class="subtle prune-note">
          {{ t('nodes.detail.pruneDryRun', { hostname, ranAt: formatDateTime(prunePlanAt) }) }}
          {{ t('nodes.detail.pruneNeverTouched') }}
        </div>
        <div
          v-if="prunePlan.result === 'failed'"
          class="prune-error"
        >
          {{ prunePlan.detail ?? t('nodes.detail.pruneError') }}
        </div>
        <template v-else>
          <div class="subtle prune-policy">
            {{ prunePolicyNote(prunePlan.prunePolicy) }}
          </div>
          <PrunePlanCategories :result="prunePlan.prune" />
          <div class="prune-foot">
            <RunOutcome
              :outcome="targetResultToOutcome(prunePlan.result)"
              :label="t('maintenance.outcome.wouldPrune')"
            />
            <span class="subtle">{{ reclaimable(prunePlan) }}</span>
          </div>
        </template>
      </template>
    </div>
  </Section>
</template>

<style scoped>
.subtle {
  color: var(--fg-subtle);
}

.card-b {
  padding: var(--space-4);
}

.prune-empty {
  font-size: var(--text-sm);
  color: var(--fg-muted);
}

.prune-note {
  font-size: var(--text-caption);
  line-height: var(--lh-normal);
  margin-bottom: var(--space-3);
}

.prune-note--inline {
  display: flex;
  gap: var(--space-2);
  align-items: center;
  margin-bottom: 0;
}

.prune-cta {
  display: flex;
  align-items: center;
  gap: var(--space-3);
  flex-wrap: wrap;
}

.prune-cta-note {
  font-size: var(--text-caption);
}

.prune-policy {
  font-size: var(--text-caption);
  margin-bottom: var(--space-2-5);
}

.prune-error {
  display: flex;
  align-items: center;
  gap: var(--space-3);
  font-size: var(--text-sm);
  color: var(--danger-fg);
}

.prune-foot {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  margin-top: var(--space-2-5);
}
</style>
