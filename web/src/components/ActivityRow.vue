<script setup lang="ts">
import { computed } from 'vue'
import { CheckCircle, XCircle, AlertCircle } from '@lucide/vue'
import type { AuditEvent } from '@/api/audit'

const props = defineProps<{
  event: AuditEvent
}>()

function formatTime(dateStr: string): string {
  return new Date(dateStr).toLocaleString(undefined, {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  })
}

const resultConfig = computed(() => {
  switch (props.event.result) {
    case 'success': return { icon: CheckCircle, cls: 'act-result--ok' }
    case 'failure': return { icon: XCircle, cls: 'act-result--danger' }
    default: return { icon: AlertCircle, cls: 'act-result--warn' }
  }
})
</script>

<template>
  <div class="act-row">
    <span
      class="act-result"
      :class="resultConfig.cls"
      :title="event.result"
    >
      <component
        :is="resultConfig.icon"
        :size="14"
        :stroke-width="2"
        aria-hidden="true"
      />
    </span>

    <span class="act-action">{{ event.action }}</span>

    <span class="act-target">
      <span class="act-target__type">{{ event.targetType }}</span>
      <span class="act-target__name">{{ event.targetName ?? event.targetId }}</span>
    </span>

    <span class="act-actor">{{ event.actor }}</span>

    <span class="act-trigger">{{ event.trigger }}</span>

    <span class="act-time">{{ formatTime(event.startedAt) }}</span>
  </div>
</template>

<style scoped>
.act-row {
  display: grid;
  grid-template-columns: 20px 1fr 1fr 1fr 80px 160px;
  align-items: center;
  gap: var(--space-3);
  padding: 10px var(--space-4);
  border-bottom: 1px solid var(--border-subtle);
  font-size: var(--text-sm);
}

.act-row:last-child {
  border-bottom: none;
}

.act-result {
  display: flex;
  align-items: center;
}

.act-result--ok { color: var(--ok); }
.act-result--danger { color: var(--danger); }
.act-result--warn { color: var(--warn); }

.act-target {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.act-target__type {
  font-size: var(--text-xs);
  color: var(--fg-faint);
  text-transform: capitalize;
}

.act-target__name {
  color: var(--fg);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.act-actor,
.act-trigger {
  color: var(--fg-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.act-trigger {
  font-size: var(--text-xs);
  text-transform: capitalize;
}

.act-time {
  font-size: var(--text-xs);
  color: var(--fg-faint);
  white-space: nowrap;
}

.act-action {
  font-family: var(--font-mono);
  font-size: var(--text-xs);
  color: var(--fg);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

@media (max-width: 768px) {
  .act-row {
    grid-template-columns: 20px 1fr 1fr;
    grid-template-rows: auto auto;
  }

  .act-actor,
  .act-trigger {
    display: none;
  }

  .act-time {
    grid-column: 3;
    text-align: right;
  }
}
</style>
