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
  JobSubstatus — the job detail header's one-line state: enabled pill, cadence, next run, and the
  last run's outcome at its absolute time (maintenance.md, Job detail).
-->

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { Job } from '@/api/maintenance'
import { describeCron } from '@/lib/cron'
import { runStatusToOutcome } from '@/lib/maintenanceOutcome'
import { useRelativeTime } from '@/composables/useTimeFormat'
import RunOutcome from '@/components/maintenance/RunOutcome.vue'
import LocalStamp from '@/components/LocalStamp.vue'

const props = defineProps<{ job: Job }>()

const { t, locale } = useI18n()

const nextIn = useRelativeTime(() => props.job.nextRun)
</script>

<template>
  <div class="wl-substatus">
    <span
      class="pill"
      :class="job.enabled ? 'ok' : 'neutral'"
    >
      {{ job.enabled ? t('maintenance.row.enabled') : t('maintenance.row.disabled') }}
    </span>
    <span class="sep">·</span>
    <span class="mono">{{ describeCron(t, locale, job.schedule, job.timezone) }}</span>
    <span class="sep">·</span>
    <span class="mono">{{ job.enabled ? t('maintenance.row.nextRun', { time: nextIn ?? '—' }) : t('maintenance.detail.schedulePaused') }}</span>
    <template v-if="job.lastRun">
      <span class="sep">·</span>
      <RunOutcome
        v-if="job.lastRun.status !== 'running'"
        :outcome="runStatusToOutcome(job.lastRun.status)"
      />
      <span
        v-else
        class="run-outcome would"
      >{{ t('maintenance.outcome.running') }}</span>
      <span class="last-run mono">
        {{ t('maintenance.row.lastRun') }}
        <LocalStamp :value="job.lastRun.startedAt" />
      </span>
    </template>
  </div>
</template>

<style scoped>
.sep {
  color: var(--fg-faint);
}

.mono {
  font-family: var(--font-mono);
}

.last-run {
  color: var(--fg-faint);
  font-size: var(--text-caption);
}
</style>
