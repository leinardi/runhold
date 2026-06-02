<script setup lang="ts">
import { computed, defineComponent } from 'vue'
import {
  Dot,
  RefreshCw,
  RotateCw,
  ScanSearch,
  TerminalSquare,
  Trash2,
} from '@lucide/vue'
import type { AuditEvent } from '@/api/audit'
import { formatTimeShort } from '@/composables/useTimeFormat'

const props = defineProps<{
  event: AuditEvent
}>()

const ACT_ICON: Record<string, ReturnType<typeof defineComponent>> = {
  'image.digest.refresh': RefreshCw,
  'image_digest_refresh': RefreshCw,
  'service.restart': RotateCw,
  'service_restart': RotateCw,
  'container.restart': RotateCw,
  'container.remove': Trash2,
  'container_remove': Trash2,
  'node.prune': Trash2,
  'node_prune': Trash2,
  'terminal.session': TerminalSquare,
  'terminal_session': TerminalSquare,
  'image.scan': ScanSearch,
  'image_scan': ScanSearch,
}

const iconComponent = computed(() => ACT_ICON[props.event.action] ?? Dot)

const iconClass = computed(() => {
  switch (props.event.result) {
    case 'success': return 'act-ic--ok'
    case 'failure': return 'act-ic--danger'
    default: return 'act-ic--warn'
  }
})

const detail = computed(() => {
  const parts = [props.event.targetType, props.event.trigger].filter(Boolean)
  return parts.join(' · ')
})
</script>

<template>
  <div class="act-row">
    <span class="act-t">{{ formatTimeShort(event.startedAt) }}</span>
    <span
      class="act-ic"
      :class="iconClass"
    >
      <component
        :is="iconComponent"
        :size="14"
        :stroke-width="1.75"
        aria-hidden="true"
      />
    </span>
    <span class="act-actor">{{ event.actor }}</span>
    <span class="act-action">{{ event.action }}</span>
    <span class="act-target">{{ event.targetName ?? event.targetId }}</span>
    <span class="act-detail">{{ detail }}</span>
  </div>
</template>

<style scoped>
.act-row {
  display: grid;
  grid-template-columns: 52px 26px 84px 168px 110px 1fr;
  align-items: center;
  gap: 10px;
  padding: 10px 15px;
  border-bottom: 1px solid var(--border-subtle);
  font-size: 12.5px;
}

.act-row:last-child {
  border-bottom: none;
}

.act-t {
  color: var(--fg-faint);
  font-size: 12px;
  font-family: var(--font-mono);
}

.act-ic {
  width: 24px;
  height: 24px;
  border-radius: var(--radius-sm);
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}

.act-ic--ok {
  color: var(--ok);
  background: var(--ok-bg);
}

.act-ic--danger {
  color: var(--danger);
  background: var(--danger-bg);
}

.act-ic--warn {
  color: var(--warn);
  background: var(--warn-bg);
}

.act-actor {
  color: var(--fg-muted);
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.act-action {
  font-family: var(--font-mono);
  font-size: 12px;
  color: var(--fg);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.act-target {
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.act-detail {
  color: var(--fg-subtle);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

@media (max-width: 768px) {
  .act-row {
    grid-template-columns: 52px 26px 1fr;
    grid-template-rows: auto auto;
    gap: 6px 10px;
  }

  .act-actor,
  .act-detail {
    display: none;
  }

  .act-target {
    grid-column: 3;
    grid-row: 2;
    font-size: 11px;
    color: var(--fg-muted);
    font-weight: 400;
  }
}
</style>
