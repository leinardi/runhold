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
import { GitCommitHorizontal } from '@lucide/vue'
import type { components } from '@/api/types.gen'
import { auditOutcomePhrase } from '@/lib/auditOutcome'
import { fmtEventTime } from '@/lib/eventFormat'
import Section from '@/components/detail/Section.vue'
import Skeleton from '@/components/ui/skeleton/Skeleton.vue'

type TimelineEntry = components['schemas']['ServiceTimelineList']['items'][number]

defineProps<{
  timelineEntries: TimelineEntry[]
  timelinePending: boolean
  timelineErrored: boolean
}>()

const { t } = useI18n()

// The audit lane's own phrase, rendered client-side by the same formatter the Activity list uses.
// The alternative would be a second English formatter in Go, which could not be translated and
// would drift from this one.
//
// The entry's result travels with it because the phrase depends on it: "timed out" and "timed out
// — outcome unknown" are the same code, and only the result says which one this row is.
function outcomePhrase(entry: TimelineEntry): string {
  return auditOutcomePhrase(t, entry.outcome, entry.result)
}

// Lane label per entry source. Spelled out rather than interpolated: the i18n lint rule
// rejects dynamic message keys, since they cannot be checked for missing translations.
function timelineSourceLabel(source: string): string {
  switch (source) {
    case 'audit': return t('workloads.detail.timelineSource.audit')
    case 'task': return t('workloads.detail.timelineSource.task')
    case 'swarm': return t('workloads.detail.timelineSource.swarm')
    case 'notify': return t('workloads.detail.timelineSource.notify')
    default: return t('workloads.detail.timelineSource.docker')
  }
}

// Human-readable label for a timeline entry's raw action token. The swarm lane's fixed set of
// Docker rollout states gets exact operator-facing phrasing; every other lane (audit action
// names, notification event names, ad hoc docker "type action" pairs) is open-ended, so those
// fall back to a generic underscore/dot-to-space humanization rather than printing the machine
// token verbatim (e.g. "rollback_started" -> "Rollback started", "service_restart" -> "service
// restart").
function timelineActionLabel(action: string): string {
  switch (action) {
    case 'updating': return t('workloads.detail.timelineAction.updating')
    case 'paused': return t('workloads.detail.timelineAction.paused')
    case 'completed': return t('workloads.detail.timelineAction.completed')
    case 'rollback_started': return t('workloads.detail.timelineAction.rollbackStarted')
    case 'rollback_paused': return t('workloads.detail.timelineAction.rollbackPaused')
    case 'rollback_completed': return t('workloads.detail.timelineAction.rollbackCompleted')
    // A machine token reads as words; anything with a space is already a sentence, and its dots
    // (a task name such as traefik.2) are part of what it says.
    default: return /\s/.test(action) ? action : action.replace(/[_.]/g, ' ')
  }
}
</script>

<template>
  <Section :title="t('workloads.detail.sections.timeline')">
    <template #icon>
      <GitCommitHorizontal :size="16" />
    </template>
    <p
      v-if="timelineErrored"
      class="spec-empty"
    >
      {{ t('workloads.detail.timelineError') }}
    </p>
    <div
      v-else-if="timelinePending"
      class="timeline"
      role="status"
    >
      <span class="sr-only">{{ t('workloads.detail.timelineLoading') }}</span>
      <div
        v-for="n in 4"
        :key="n"
        class="tl-row"
        aria-hidden="true"
      >
        <Skeleton class="tl-skel-tm" />
        <Skeleton class="tl-skel-dot" />
        <Skeleton class="tl-skel-tx" />
      </div>
    </div>
    <div
      v-else-if="timelineEntries.length"
      class="timeline"
    >
      <div
        v-for="entry in timelineEntries"
        :key="entry.id"
        class="tl-row"
        :class="entry.kind"
      >
        <span class="tm">{{ fmtEventTime(entry.at) }}</span>
        <span class="dot" />
        <span class="tx">
          {{ timelineActionLabel(entry.action) }}
          <template v-if="outcomePhrase(entry)"> · {{ outcomePhrase(entry) }}</template>
          <template v-if="entry.summary"> · {{ entry.summary }}</template>
          <template v-if="entry.node"> · {{ entry.node }}</template>
          <span class="src">{{ timelineSourceLabel(entry.source) }}</span>
        </span>
      </div>
    </div>
    <p
      v-else
      class="spec-empty"
    >
      {{ t('workloads.detail.noTimeline') }}
    </p>
  </Section>
</template>

<style scoped>
/* Mirrors .tl-row's column widths (.tm/.dot/.tx in main.css) so the loading state doesn't
   shift layout once real entries render. */
.tl-skel-tm {
  width: 64px;
  height: 12px;
  flex: none;
}

.tl-skel-dot {
  width: 7px;
  height: 7px;
  margin-top: var(--space-1);
  flex: none;
  border-radius: 50%;
}

.tl-skel-tx {
  height: 14px;
  flex: 1;
}
</style>
