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

<!--
  DryRunSheet — previews a job run without persisting or mutating anything.
  Calls POST /api/jobs/{name}/run with dryRun:true (a real synchronous 200 response, not a
  simulated wait) and renders the resulting blast radius + per-target preview.
-->

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { DialogContent, DialogOverlay, DialogPortal, DialogRoot, DialogTitle } from 'reka-ui'
import { X, Loader2, GitCompare, Trash2 } from '@lucide/vue'
import type { Job } from '@/api/maintenance'
import { runJob } from '@/api/mutations'
import { errorMessage } from '@/api/client'
import type { MaintenanceRun } from '@/api/maintenance'
import { aggregatePruneResult } from '@/lib/pruneFormat'
import { joinNames, withAside } from '@/lib/punctuation'
import { usePruneCopy } from '@/composables/usePruneCopy'
import { Button } from '@/components/ui/button'
import TargetResultsTable from './TargetResultsTable.vue'
import PrunePlanCategories from './PrunePlanCategories.vue'
import { useSwarmServiceNodes } from '@/composables/useSwarmServiceNodes'

const props = defineProps<{
  open: boolean
  job: Job | null
}>()

const emit = defineEmits<{
  close: []
  runNow: [job: Job]
}>()

const { t } = useI18n()
const { pruneBlastHeadline, prunePolicyNote } = usePruneCopy()

type Phase = 'loading' | 'done' | 'error'
const phase = ref<Phase>('loading')
const report = ref<MaintenanceRun | null>(null)
const errorMsg = ref('')

// Bumped on every open/close transition so a request left in flight from a previous job (or a
// closed sheet) can never overwrite state for whatever is showing now.
let requestSeq = 0

watch(
  () => props.open,
  // fallow-ignore-next-line complexity
  async (isOpen) => {
    const seq = ++requestSeq
    if (!isOpen || !props.job) return
    phase.value = 'loading'
    report.value = null
    try {
      const result = await runJob(props.job.name, true)
      if (seq !== requestSeq) return
      report.value = result as MaintenanceRun
      phase.value = 'done'
    } catch (err) {
      if (seq !== requestSeq) return
      errorMsg.value = errorMessage(err, t('maintenance.dryRun.error'))
      phase.value = 'error'
    }
  },
)

const isPrune = computed(() => props.job?.type === 'prune')

// A Swarm service's line names no node; the sheet shows where it runs (maintenance.md, Dry run).
const { nodesOf } = useSwarmServiceNodes(() => props.open && !isPrune.value)

// The skipped targets by the reason each gives, so the headline says what held them back rather
// than only how few would refresh (QA-188): "18 skipped: semver pinned (12), monitor-only (6)".
function skippedBreakdown(run: MaintenanceRun, count: number): string {
  const byReason = new Map<string, number>()
  for (const target of (run.targets ?? []).filter((line) => line.result === 'skipped')) {
    // The runner words a skipped line "skipped: <reason>"; the headline already says skipped.
    const reason = target.detail?.replace(/^skipped:\s*/i, '') || t('maintenance.dryRun.noReason')
    byReason.set(reason, (byReason.get(reason) ?? 0) + 1)
  }
  const reasons = joinNames([...byReason].map(([reason, n]) => (n > 1 ? withAside(reason, n) : reason)))
  return reasons
    ? t('maintenance.dryRun.skipped', { n: count, reasons }, count)
    : t('maintenance.dryRun.skippedNoReasons', { n: count }, count)
}

const blastHeadline = computed(() => {
  if (!report.value) return ''
  if (isPrune.value) return pruneBlastHeadline(report.value, report.value.prunePolicy)
  const summary = report.value.summary
  if (!summary) return ''
  const blast = t('maintenance.dryRun.blast', { would: summary.updated, scanned: summary.scanned })
  return summary.skipped ? `${blast} · ${skippedBreakdown(report.value, summary.skipped)}` : blast
})

const policyNote = computed(() => {
  const policy = report.value?.prunePolicy
  return policy ? prunePolicyNote(policy) : null
})

const pruneAggregate = computed(() => aggregatePruneResult(report.value?.targets ?? []))
</script>

<template>
  <DialogRoot
    :open="open"
    @update:open="(isOpen) => !isOpen && emit('close')"
  >
    <DialogPortal>
      <div
        v-if="open"
        class="modal-wrap"
      >
        <!-- Escape and a click on the scrim both reach Reka's dismiss, which closes through update:open. -->
        <DialogOverlay class="scrim" />
        <DialogContent
          class="modal wide dryrun"
          aria-modal="true"
          :aria-describedby="undefined"
        >
          <div class="dr-head">
            <span class="dr-ic">
              <Trash2
                v-if="isPrune"
                :size="17"
                :stroke-width="1.75"
              />
              <GitCompare
                v-else
                :size="17"
                :stroke-width="1.75"
              />
            </span>
            <div class="dr-sub">
              <DialogTitle class="dr-title">
                {{ t('maintenance.dryRun.title', { name: job?.name ?? '' }) }}
              </DialogTitle>
              <div class="dr-schedule mono">
                {{ job?.schedule }}
              </div>
            </div>
            <button
              class="iconact"
              :aria-label="t('common.close')"
              @click="emit('close')"
            >
              <X :size="16" />
            </button>
          </div>

          <div class="dr-body">
            <div
              v-if="phase === 'loading'"
              class="dr-running"
            >
              <Loader2
                :size="16"
                class="spin"
                aria-hidden="true"
              />
              {{ t('maintenance.dryRun.computing') }}
            </div>
            <div
              v-else-if="phase === 'error'"
              class="dr-error"
            >
              {{ errorMsg }}
            </div>
            <template v-else-if="report">
              <div class="dr-blast">
                <span class="dr-blast-t">{{ blastHeadline }}</span>
              </div>
              <div
                v-if="policyNote"
                class="dr-policy"
              >
                {{ policyNote }}
              </div>
              <PrunePlanCategories
                v-if="isPrune"
                :result="pruneAggregate"
              />
              <TargetResultsTable
                :rows="report.targets ?? []"
                :service-nodes="nodesOf"
              />
              <ul class="dr-notes">
                <li>{{ t('maintenance.dryRun.noteNoMutation') }}</li>
                <li v-if="isPrune">
                  {{ t('maintenance.dryRun.noteNeverTouched') }}
                </li>
                <li>{{ t('maintenance.dryRun.noteIac') }}</li>
              </ul>
            </template>
          </div>

          <div class="dr-foot">
            <Button
              variant="secondary"
              @click="emit('close')"
            >
              {{ t('common.close') }}
            </Button>
            <Button
              :variant="isPrune ? 'danger-solid' : 'default'"
              :disabled="phase !== 'done' || !job"
              @click="job && emit('runNow', job)"
            >
              {{ t('maintenance.action.runNow') }}…
            </Button>
          </div>
        </DialogContent>
      </div>
    </DialogPortal>
  </DialogRoot>
</template>

<style scoped>
/* The kit's dry-run sheet is wider than .wide: the per-target table needs the room. On a phone,
   dialog.css's bottom sheet takes the full width instead. */
@media (min-width: 769px) {
  .modal.dryrun {
    width: min(660px, calc(100vw - var(--space-8)));
    max-width: 660px;
  }
}

.dr-head {
  display: flex;
  align-items: center;
  gap: var(--space-3);
  padding: var(--space-4);
  border-bottom: 1px solid var(--border-subtle);
}

.dr-ic {
  color: var(--fg-subtle);
  display: flex;
}

.dr-sub {
  flex: 1;
  min-width: 0;
}

.dr-title {
  margin: 0;
  font-size: var(--text-base);
  font-weight: var(--weight-semibold);
  color: var(--fg);
}

.dr-schedule {
  font-size: var(--text-caption);
  color: var(--fg-muted);
  margin-top: var(--space-0-5);
}

.dr-body {
  padding: var(--space-4);
  display: flex;
  flex-direction: column;
  gap: var(--space-3-5);
}

.dr-running {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  color: var(--fg-muted);
  font-size: var(--text-sm);
  padding: var(--space-6) 0;
  justify-content: center;
}

.dr-error {
  color: var(--danger-fg);
  font-size: var(--text-sm);
}

.dr-blast {
  background: var(--info-bg);
  border: 1px solid var(--info-border);
  border-radius: var(--radius-md);
  padding: var(--space-3);
}

.dr-blast-t {
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
  color: var(--info-fg);
}

.dr-policy {
  font-size: var(--text-caption);
  color: var(--fg-muted);
}

.dr-notes {
  margin: 0;
  padding-left: var(--space-4);
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
  font-size: var(--text-caption);
  color: var(--fg-muted);
}

.dr-foot {
  display: flex;
  justify-content: flex-end;
  gap: var(--space-2);
  padding: var(--space-3-5) var(--space-4);
  border-top: 1px solid var(--border-subtle);
}

.spin {
  animation: spin 1s linear infinite;
}

@keyframes spin {
  to { transform: rotate(360deg); }
}
</style>
