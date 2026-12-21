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
  JobLastRunSection — the job detail's Last run outcome card: the run's outcome, time, trigger and
  duration, its counts, its per-target results and the way to its audit entries (maintenance.md,
  Job detail).
-->

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowUpRight, ClipboardCheck } from '@lucide/vue'
import type { Job, MaintenanceRun } from '@/api/maintenance'
import { durationLabel, runCountsLine, runStatusToOutcome, triggerLabel } from '@/lib/maintenanceOutcome'
import LocalStamp from '@/components/LocalStamp.vue'
import Section from '@/components/detail/Section.vue'
import RunOutcome from './RunOutcome.vue'
import TargetResultsTable from './TargetResultsTable.vue'

const props = defineProps<{
  job: Job
  /** The last run with its targets, once fetched. */
  run: MaintenanceRun | null | undefined
  pending: boolean
}>()

const { t } = useI18n()

// The list's copy of the last run answers the header before the full report arrives.
const header = computed(() => props.run ?? props.job.lastRun ?? null)

// A report can count more targets than it lists; those it leaves out had nothing to report.
const more = computed(() => {
  const run = props.run
  if (!run?.summary) return null
  const unlisted = run.summary.scanned - (run.targets?.length ?? 0)
  if (unlisted <= 0) return null
  return run.jobType === 'digest_refresh'
    ? t('maintenance.detail.lastRun.moreDigestCurrent', { n: unlisted }, unlisted)
    : t('maintenance.detail.lastRun.more', { n: unlisted }, unlisted)
})

const auditLink = computed(() => (header.value ? { path: '/activity', query: { runId: header.value.runId } } : '/activity'))
</script>

<template>
  <Section :title="t('maintenance.detail.sections.lastRunOutcome')">
    <template #icon>
      <ClipboardCheck :size="16" />
    </template>
    <template
      v-if="header"
      #right
    >
      <span class="lr-meta">
        <RunOutcome
          v-if="header.status !== 'running'"
          :outcome="runStatusToOutcome(header.status)"
        />
        <span
          v-else
          class="run-outcome would"
        >{{ t('maintenance.outcome.running') }}</span>
        <span class="lr-when"><LocalStamp :value="header.startedAt" /> · {{ triggerLabel(t, header) }} · {{ durationLabel(header) }}</span>
      </span>
    </template>
    <!-- A job with no run has no report to wait for, though its disabled query reads pending. -->
    <div
      v-if="pending && job.lastRun"
      class="section-loading"
    >
      {{ t('common.loading') }}
    </div>
    <template v-else-if="run">
      <div
        v-if="runCountsLine(t, run)"
        class="lr-summary"
      >
        {{ runCountsLine(t, run) }}
      </div>
      <TargetResultsTable
        :rows="run.targets ?? []"
        :more="more"
      />
      <div class="lr-foot">
        <span class="lr-note">{{ t('maintenance.detail.lastRun.auditNote') }}</span>
        <router-link
          :to="auditLink"
          class="dash-link"
        >
          {{ t('maintenance.detail.viewAuditEntries') }}<ArrowUpRight
            :size="13"
            aria-hidden="true"
          />
        </router-link>
      </div>
    </template>
    <p
      v-else
      class="lr-empty"
    >
      {{ t('maintenance.row.noRunsYet') }}
    </p>
  </Section>
</template>

<style scoped>
.lr-meta {
  display: inline-flex;
  align-items: center;
  gap: var(--space-2-5);
}

.lr-when {
  font-family: var(--font-mono);
  font-size: var(--text-caption);
  color: var(--fg-faint);
}

.lr-summary {
  font-family: var(--font-mono);
  font-size: var(--text-sm);
  color: var(--fg);
  margin-bottom: var(--space-3);
}

.lr-foot {
  display: flex;
  align-items: center;
  gap: var(--space-3);
  margin-top: var(--space-3);
  flex-wrap: wrap;
}

.lr-note {
  font-size: var(--text-caption);
  color: var(--fg-subtle);
}

.dash-link {
  margin-left: auto;
  display: inline-flex;
  align-items: center;
  gap: var(--space-1);
  font-size: var(--text-caption);
  font-weight: var(--weight-semibold);
  color: var(--fg-subtle);
  text-decoration: none;
}

.dash-link:hover {
  color: var(--primary);
}

.section-loading {
  padding: var(--space-4);
  color: var(--fg-muted);
  font-size: var(--text-sm);
}

.lr-empty {
  margin: 0;
  font-size: var(--text-sm);
  color: var(--fg-muted);
}

@media (max-width: 768px) {
  .dash-link {
    margin-left: 0;
  }
}
</style>
