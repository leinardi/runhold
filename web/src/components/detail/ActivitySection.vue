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
import { useI18n } from 'vue-i18n'
import { History } from '@lucide/vue'
import type { AuditEvent } from '@/api/audit'
import { fmtEventTime, eventKind } from '@/lib/eventFormat'
import { formatRelative, useNowTick } from '@/composables/useTimeFormat'
import { useAuditResultLabel } from '@/composables/useAuditResultLabel'
import { useAuditEventSummary } from '@/composables/useAuditOutcomePhrase'
import Section from '@/components/detail/Section.vue'

const props = defineProps<{
  title: string
  events: AuditEvent[]
  emptyText: string
}>()

const { t } = useI18n()
const auditResultLabel = useAuditResultLabel()
const summary = useAuditEventSummary()
// The age of the last action moves while the page is open (QA-189).
const now = useNowTick()

// The most recent Runhold action, its result and when, before the list (workloads.md § Required
// Information), in the words Activity uses rather than as an audit key (QA-100).
const lastAction = computed(() => {
  const latest = props.events[0]
  return latest
    ? [summary(latest), auditResultLabel(latest.result), formatRelative(latest.startedAt, now.value)].join(' · ')
    : t('detail.activity.noneRecorded')
})
</script>

<template>
  <Section :title="title">
    <template #icon>
      <History :size="16" />
    </template>
    <div class="last-action">
      <span class="la-k">{{ t('detail.activity.lastAction') }}</span>
      <span class="la-v">{{ lastAction }}</span>
    </div>
    <div
      v-if="events.length"
      class="act-mini"
    >
      <div
        v-for="event in events"
        :key="event.operationId"
        class="am-row"
      >
        <span
          class="am-dot"
          :class="eventKind(event.result)"
          role="img"
          :title="auditResultLabel(event.result)"
          :aria-label="auditResultLabel(event.result)"
        />
        <span class="am-t">{{ fmtEventTime(event.startedAt) }}</span>
        <!-- What happened, in the words the Activity page's Detail column uses; the dot is the result. -->
        <span class="am-detail">{{ summary(event) }}</span>
      </div>
    </div>
    <p
      v-else
      class="spec-empty"
    >
      {{ emptyText }}
    </p>
  </Section>
</template>

<style scoped>
.act-mini {
  display: flex;
  flex-direction: column;
}

.last-action {
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
  padding: var(--space-2-5) var(--space-3);
  border-radius: var(--radius-md);
  background: var(--surface-1);
  border: 1px solid var(--border-subtle);
  margin-bottom: var(--space-3);
}

.la-k {
  font-family: var(--font-cond);
  font-size: var(--text-nano);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  color: var(--fg-faint);
}

.la-v {
  font-size: var(--text-sm);
  color: var(--fg);
}
</style>
