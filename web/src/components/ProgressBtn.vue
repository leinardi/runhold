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
  ProgressBtn — inline three-state button for never-modal job progress.
  States: idle → running → done (auto-resets to idle after ~3s).
  Use for "Run now" actions in Maintenance rows.
-->

<script setup lang="ts">
import { ref } from 'vue'
import { CheckCircle, Loader2, Play } from '@lucide/vue'
import { useI18n } from 'vue-i18n'

type BtnState = 'idle' | 'running' | 'done'

const props = defineProps<{
  idleLabel?: string
  size?: 'sm' | 'default'
}>()

const emit = defineEmits<{ run: [] }>()

const { t } = useI18n()

const state = ref<BtnState>('idle')

function handleClick() {
  if (state.value !== 'idle') return
  state.value = 'running'
  emit('run')
}

function complete() {
  state.value = 'done'
  setTimeout(() => { state.value = 'idle' }, 3000)
}

defineExpose({ complete })
</script>

<template>
  <button
    class="dl-btn dl-btn-primary"
    :class="props.size === 'sm' ? 'dl-btn-sm' : ''"
    :disabled="state === 'running'"
    :aria-busy="state === 'running'"
    @click="handleClick"
  >
    <Loader2
      v-if="state === 'running'"
      :size="14"
      class="spin"
      aria-hidden="true"
    />
    <CheckCircle
      v-else-if="state === 'done'"
      :size="14"
      aria-hidden="true"
    />
    <Play
      v-else
      :size="14"
      aria-hidden="true"
    />
    <span v-if="state === 'running'">{{ t('common.running') }}</span>
    <span v-else-if="state === 'done'">{{ t('common.done') }}</span>
    <span v-else>{{ props.idleLabel ?? t('maintenance.action.runNow') }}</span>
  </button>
</template>

<style scoped>
.spin {
  animation: spin 1s linear infinite;
}

@keyframes spin {
  to { transform: rotate(360deg); }
}
</style>
