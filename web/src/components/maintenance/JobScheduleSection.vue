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
  JobScheduleSection — the job detail's Schedule card: when it runs, what happens on overlap and on
  failure, and where it is configured (maintenance.md, Job detail).
-->

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { CalendarClock } from '@lucide/vue'
import type { Job } from '@/api/maintenance'
import { describeCron } from '@/lib/cron'
import { formatUtcStamp } from '@/composables/useTimeFormat'
import Section from '@/components/detail/Section.vue'
import KV from '@/components/detail/KV.vue'
import CopyableId from '@/components/detail/CopyableId.vue'

const props = defineProps<{ job: Job }>()

const { t, locale } = useI18n()

const rows = computed(() => {
  const job = props.job
  // Every row wraps (QA-170), as Scope & targets does: on a phone a one-line cut hid each value's end.
  return [
    { k: t('maintenance.detail.fields.cadence'), slot: 'cadence', wrap: true },
    {
      k: t('maintenance.detail.fields.nextRun'),
      v: job.enabled
        ? (job.nextRun ? `${formatUtcStamp(job.nextRun)} ${t('common.utc')}` : null)
        : t('maintenance.detail.fields.nextRunPaused'),
      mono: job.enabled,
      wrap: true,
    },
    { k: t('maintenance.detail.fields.overlap'), v: t('maintenance.detail.fields.overlapValue'), wrap: true },
    {
      k: t('maintenance.detail.fields.onFailure'),
      v: job.notifyOnFailure ? t('maintenance.detail.fields.onFailureNotify') : t('maintenance.detail.fields.onFailureRecord'),
      wrap: true,
    },
    { k: t('maintenance.detail.fields.configSource'), slot: 'source', wrap: true },
  ]
})
</script>

<template>
  <Section :title="t('maintenance.detail.sections.schedule')">
    <template #icon>
      <CalendarClock :size="16" />
    </template>
    <KV :rows="rows">
      <template #cadence>
        <!-- Cron and its human form together: cron literacy varies across operators. -->
        <span class="mono">{{ job.schedule }}</span><span class="subtle"> — {{ describeCron(t, locale, job.schedule, job.timezone) }}</span>
      </template>
      <!-- The config key, never the file's path, which would tell every viewer where the controller
           keeps its configuration. -->
      <template #source>
        <span class="source">
          <CopyableId
            :value="job.configKey"
            :what="t('maintenance.detail.fields.configKeyWhat')"
          />
          <span class="subtle note">{{ t('maintenance.detail.fields.configNote') }}</span>
        </span>
      </template>
    </KV>
  </Section>
</template>

<style scoped>
.mono {
  font-family: var(--font-mono);
}

.subtle {
  color: var(--fg-subtle);
}

.source {
  white-space: normal;
}

.note {
  display: block;
  margin-top: var(--space-1);
}
</style>
