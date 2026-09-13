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
import { History } from '@lucide/vue'
import type { AuditEvent } from '@/api/audit'
import { fmtEventTime, eventKind } from '@/lib/eventFormat'
import { useAuditResultLabel } from '@/composables/useAuditResultLabel'
import Section from '@/components/detail/Section.vue'

withDefaults(defineProps<{
  title: string
  events: AuditEvent[]
  emptyText: string
  // The workload page names who ran each operation; the container page lists the action alone.
  showActor?: boolean
}>(), {
  showActor: false,
})

const auditResultLabel = useAuditResultLabel()
</script>

<template>
  <Section :title="title">
    <template #icon>
      <History :size="16" />
    </template>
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
        <span class="am-action">{{ event.action }}</span>
        <span
          v-if="showActor && event.actor"
          class="am-detail"
        >{{ event.actor }}</span>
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
</style>
