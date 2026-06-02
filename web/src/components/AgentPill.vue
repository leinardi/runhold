<script setup lang="ts">
import { computed } from 'vue'

type AgentStatus = 'online' | 'degraded' | 'offline'

const props = defineProps<{
  status: AgentStatus
}>()

const label = computed(() => {
  return props.status.charAt(0).toUpperCase() + props.status.slice(1)
})
</script>

<template>
  <span
    class="agent-pill"
    :class="`agent-pill--${status}`"
  >
    <span
      class="agent-pill__dot"
      :class="{ 'agent-pill__dot--pulse': status === 'online' }"
      aria-hidden="true"
    />
    {{ label }}
  </span>
</template>

<style scoped>
.agent-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: var(--text-xs);
  font-weight: 500;
  border-radius: var(--radius-full);
  padding: 2px 8px 2px 6px;
  border: 1px solid transparent;
}

.agent-pill--online {
  background: var(--agent-online-bg, var(--ok-bg));
  border-color: var(--agent-online-border, var(--ok-border));
  color: var(--agent-online, var(--ok));
}

.agent-pill--degraded {
  background: var(--agent-degraded-bg, var(--warn-bg));
  border-color: var(--agent-degraded-border, var(--warn-border));
  color: var(--agent-degraded, var(--warn));
}

.agent-pill--offline {
  background: var(--agent-offline-bg, var(--surface-3));
  border-color: var(--agent-offline-border, var(--border-default));
  color: var(--agent-offline, var(--fg-muted));
}

.agent-pill__dot {
  width: 7px;
  height: 7px;
  border-radius: var(--radius-full);
  flex-shrink: 0;
}

.agent-pill--online .agent-pill__dot {
  background: var(--agent-online, var(--ok));
}

.agent-pill--degraded .agent-pill__dot {
  background: var(--agent-degraded, var(--warn));
}

.agent-pill--offline .agent-pill__dot {
  background: var(--agent-offline, var(--fg-muted));
}

@keyframes pulse {
  0%, 100% { opacity: 1; }
  50% { opacity: 0.4; }
}

.agent-pill__dot--pulse {
  animation: pulse 2s var(--ease-out) infinite;
}
</style>
