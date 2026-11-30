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
import { useQuery } from '@tanstack/vue-query'
import { History } from '@lucide/vue'
import { auditKeys, listAuditEvents, type AuditEvent } from '@/api/audit'
import { eventKind, fmtEventTime } from '@/lib/eventFormat'
import { useAuditResultLabel } from '@/composables/useAuditResultLabel'
import { useAuditEventSummary } from '@/composables/useAuditOutcomePhrase'
import { useRelativeTime } from '@/composables/useTimeFormat'
import { NO_VALUE } from '@/lib/statsFormat'
import Section from '@/components/detail/Section.vue'

const props = defineProps<{
  nodeId: string
  isOffline: boolean
  /** When the agent was last heard from, for the offline card's "nothing since" line. */
  lastSeenAt: string | null | undefined
}>()

const { t } = useI18n()
const auditResultLabel = useAuditResultLabel()
// The phrase Activity shows for the same event, as the workload's Recent activity reads it: an
// action name alone cannot tell a prune from its dry-run preview, or say what either reclaimed.
const summary = useAuditEventSummary()

// Each event as its action and what it acted on, then the phrase Activity shows for it (QA-171):
// "container.stop media-web-1 · stopped running container". The node itself goes unnamed on its own
// page, and a phrase that is only the action name again is not repeated.
// A terminal start's phrase names the node it was accepted on, which on this node's own page is
// the page itself (QA-209): the phrase is read without it.
function withoutNode(event: AuditEvent): AuditEvent {
  const terminal = event.outcome?.terminal
  if (!event.outcome || !terminal?.node) return event

  return { ...event, outcome: { ...event.outcome, terminal: { ...terminal, node: undefined } } }
}

function eventLine(event: AuditEvent): string {
  const target = event.targetType === 'node' ? null : (event.targetName ?? event.targetId)
  const head = target ? `${event.action} ${target}` : event.action
  const phrase = summary(withoutNode(event))

  return phrase === event.action ? head : `${head} · ${phrase}`
}

const EVENT_LIMIT = 10

// Every event recorded on this node, not only those that target it: a container restart, a
// terminal session or a network removal here is this node's history as much as a prune is.
const { data: auditData } = useQuery({
  queryKey: computed(() => auditKeys.list({ nodeId: props.nodeId, limit: EVENT_LIMIT })),
  queryFn: ({ signal }) => listAuditEvents({ nodeId: props.nodeId, limit: EVENT_LIMIT }, signal),
})

const auditEvents = computed(() => auditData.value?.events ?? [])
// Counted in seconds on a clock of its own: nothing refetches an offline node's card to move it.
const lastSeenAgo = useRelativeTime(() => props.lastSeenAt, { seconds: true })
</script>

<template>
  <Section
    :title="t('nodes.detail.card.recentNodeEvents')"
    :pad="false"
  >
    <template #icon>
      <History
        :size="16"
        :stroke-width="1.75"
      />
    </template>
    <div class="card-b card-b--compact">
      <div
        v-if="isOffline"
        class="subtle card-note card-note--compact"
      >
        {{ t('nodes.detail.noEventsOffline', { relative: lastSeenAgo ?? NO_VALUE }) }}
      </div>
      <div
        v-else-if="auditEvents.length"
        class="timeline"
      >
        <div
          v-for="event in auditEvents"
          :key="event.operationId"
          class="tl-row"
          :class="eventKind(event.result)"
        >
          <span class="tm">{{ fmtEventTime(event.startedAt) }}</span>
          <span
            class="dot"
            role="img"
            :title="auditResultLabel(event.result)"
            :aria-label="auditResultLabel(event.result)"
          />
          <span class="tx">{{ eventLine(event) }}</span>
        </div>
      </div>
      <p
        v-else
        class="subtle card-note"
      >
        {{ t('nodes.detail.noEvents') }}
      </p>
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

.card-b--compact {
  padding-top: var(--space-1-5);
  padding-bottom: var(--space-1-5);
}

.card-note {
  font-size: var(--text-sm);
  padding: var(--space-2) 0;
  line-height: var(--lh-normal);
}

.card-note--compact {
  padding: var(--space-1-5) 0;
}

/* .timeline / .tl-row live in styles/main.css — one source for the shared stream. */
</style>
