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

type AgentStatus = 'online' | 'degraded' | 'offline' | 'unknown'

const props = defineProps<{
  status: AgentStatus
}>()

const { t } = useI18n()

// Each key is written out rather than built from the status, so the linter can check it and a
// translator can find it; the switch is exhaustive, so a new status fails typecheck here.
function statusLabel(status: AgentStatus): string {
  switch (status) {
    case 'online': return t('badges.agent.online')
    case 'degraded': return t('badges.agent.degraded')
    case 'offline': return t('badges.agent.offline')
    case 'unknown': return t('badges.agent.unknown')
  }
}

const label = computed(() => statusLabel(props.status))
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
  gap: var(--space-1-5);
  height: 22px;
  padding: 0 var(--space-2-5) 0 var(--space-2);
  border-radius: var(--radius-full);
  border: 1px solid transparent;
  font-family: var(--font-cond);
  font-size: var(--text-micro);
  font-weight: var(--weight-semibold);
  letter-spacing: var(--tracking-caps-tight);
  text-transform: uppercase;
}

.agent-pill--online {
  background: var(--ok-bg);
  border-color: var(--ok-border);
  color: var(--agent-online);
}

.agent-pill--degraded {
  background: var(--warn-bg);
  border-color: var(--warn-border);
  color: var(--agent-degraded);
}

.agent-pill--offline {
  background: var(--warn-bg);
  border-color: var(--warn-border);
  color: var(--agent-offline);
}

.agent-pill--unknown {
  background: var(--surface-2);
  border-color: var(--border-subtle);
  color: var(--text-2);
}

.agent-pill__dot {
  width: 6px;
  height: 6px;
  border-radius: var(--radius-full);
  flex-shrink: 0;
}

.agent-pill--online .agent-pill__dot {
  background: var(--agent-online);
  box-shadow: 0 0 0 3px var(--ok-bg);
}

.agent-pill--degraded .agent-pill__dot {
  background: var(--agent-degraded);
}

.agent-pill--offline .agent-pill__dot {
  width: 7px;
  height: 7px;
  background: transparent;
  border: 1.5px solid var(--agent-offline);
}

@keyframes pulse {
  0%, 100% { opacity: 1; }
  50% { opacity: 0.4; }
}

.agent-pill__dot--pulse {
  animation: pulse 2s var(--ease-out) infinite;
}

@media (prefers-reduced-motion: reduce) {
  .agent-pill__dot--pulse {
    animation: none;
  }
}
</style>
