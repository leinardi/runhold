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

<!--
  LogsSourceSelect — which of a service's tasks the Logs tab streams: all of them, the aggregated
  stream, or one task's container. A failed list says so in the selector's own slot rather than
  vanishing, because a missing selector is what a single-instance service looks like.
-->

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { AlertCircle } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import { ALL_LOG_SOURCES, type LogSource } from '@/composables/useLogSources'

defineProps<{
  sources: LogSource[]
  loading: boolean
  // Why there is no list, when there is none; the aggregated stream runs regardless.
  error: string | null
  showSelector: boolean
}>()

const selected = defineModel<string>({ required: true })

const emit = defineEmits<{
  retry: []
}>()

const { t } = useI18n()
</script>

<template>
  <div
    v-if="error"
    class="logs-source-error"
  >
    <AlertCircle
      :size="13"
      :stroke-width="1.75"
      class="logs-source-error__icon"
      aria-hidden="true"
    />
    <span :title="error">{{ t('drawer.logs.sourcesError') }}</span>
    <Button
      variant="ghost"
      size="sm"
      @click="emit('retry')"
    >
      {{ t('drawer.logs.sourcesRetry') }}
    </Button>
  </div>
  <label
    v-else-if="loading || showSelector"
    class="logs-select"
  >
    <span class="faint">{{ t('drawer.terminal.taskLabel') }}</span>
    <select
      v-model="selected"
      :disabled="loading"
      :aria-label="t('drawer.logs.sourceAriaLabel')"
    >
      <option :value="ALL_LOG_SOURCES">{{ t('drawer.logs.sourceAll') }}</option>
      <template v-if="!loading">
        <option
          v-for="source in sources"
          :key="source.value"
          :value="source.value"
        >
          {{ source.label }}
        </option>
      </template>
    </select>
  </label>
</template>

<style scoped src="./runtimeTab.css"></style>

<style scoped>
.logs-source-error {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  color: var(--fg-muted);
  font-size: var(--text-caption);
  font-weight: var(--weight-semibold);
  white-space: nowrap;
}

.logs-source-error__icon {
  color: var(--danger);
}

.logs-select:has(select:disabled) {
  cursor: progress;
  opacity: 0.5;
}
</style>
