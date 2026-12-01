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
  RetryCountdown — "retry in 4s · attempt 3" mono/tabular display.
  Reads retryAt (epoch ms) and attempt number as props (dumb component).
  Doubling-backoff cap logic lives in useConnectionState.scheduleRetry().
  Spec: docs/features/ui/visual/states.md § Connection lost.
-->

<script setup lang="ts">
import { ref, onMounted, onUnmounted, computed } from 'vue'
import { useI18n } from 'vue-i18n'

const props = defineProps<{
  retryAt: number | null
  attempt: number
}>()

const { t } = useI18n()

const now = ref(Date.now())
let timer: ReturnType<typeof setInterval> | null = null

onMounted(() => { timer = setInterval(() => { now.value = Date.now() }, 500) })
onUnmounted(() => { if (timer) clearInterval(timer) })

const secondsLeft = computed(() => {
  if (!props.retryAt) return 0
  return Math.max(0, Math.ceil((props.retryAt - now.value) / 1000))
})
</script>

<template>
  <span class="mono">
    {{ t('connection.retryIn', { seconds: secondsLeft }) }}
    · {{ t('connection.attempt', { n: props.attempt }) }}
  </span>
</template>
