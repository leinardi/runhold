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
import { CloudOff } from '@lucide/vue'

defineProps<{
  message: string
  detail?: string
}>()
</script>

<template>
  <div
    class="error-banner"
    role="alert"
    aria-live="assertive"
  >
    <CloudOff
      :size="15"
      :stroke-width="1.75"
      aria-hidden="true"
    />
    <span>{{ message }}</span>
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
  background: var(--danger-bg);
  border-bottom: 1px solid var(--danger-border);
  color: var(--danger-fg);
  padding: var(--space-2) var(--space-6);
  font-size: var(--text-caption);
}

.error-banner__detail {
  margin-left: auto;
  font-family: var(--font-mono);
  font-size: var(--text-caption);
  color: var(--fg-muted);
}
</style>
