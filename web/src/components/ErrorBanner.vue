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
import { CloudOff, WifiOff } from '@lucide/vue'

// A banner states one of two different things, and they are not the same severity: the controller
// is unreachable (danger — nothing works), or something is degraded (warn — the page will not
// update itself, but every action still dispatches).
const props = withDefaults(
  defineProps<{
    message: string
    detail?: string
    variant?: 'danger' | 'warn'
  }>(),
  { detail: undefined, variant: 'danger' },
)

const icon = computed(() => (props.variant === 'warn' ? WifiOff : CloudOff))
</script>

<template>
  <div
    class="error-banner"
    :class="`error-banner--${variant}`"
    :role="variant === 'warn' ? 'status' : 'alert'"
  >
    <component
      :is="icon"
      :size="15"
      :stroke-width="1.75"
      aria-hidden="true"
    />
    <span>{{ message }}</span>
    <!-- Live detail that belongs beside the message, such as the reconnect countdown. -->
    <slot />
    <span
      v-if="detail"
      class="error-banner__detail"
    >{{ detail }}</span>
  </div>
</template>

<style scoped>
.error-banner {
  display: flex;
  align-items: center;
  gap: var(--space-2-5);
  padding: var(--space-2) var(--space-6);
  font-size: var(--text-caption);
}

.error-banner--danger {
  background: var(--danger-bg);
  border-bottom: 1px solid var(--danger-border);
  color: var(--danger-fg);
}

.error-banner--warn {
  background: var(--warn-bg);
  border-bottom: 1px solid var(--warn-border);
  color: var(--warn-fg);
}

.error-banner :slotted(*) {
  font-family: var(--font-mono);
  font-size: var(--text-caption);
  color: var(--fg-muted);
}

.error-banner__detail {
  margin-left: auto;
  font-family: var(--font-mono);
  font-size: var(--text-caption);
  color: var(--fg-muted);
}
</style>
