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
  Uptime — how long something has been running ("45s", "3m", "2h"), counted in seconds and kept
  current: it ticks every second, so an instance's age moves while the page is open (QA-189).
-->

<script setup lang="ts">
import { computed } from 'vue'
import { formatUptime, useNowTick } from '@/composables/useTimeFormat'

const props = defineProps<{
  startedAt: string | null | undefined
}>()

const now = useNowTick({ seconds: true })
const text = computed(() => formatUptime(props.startedAt, { seconds: true, now: now.value }))
</script>

<template>
  <time
    v-if="startedAt"
    :datetime="startedAt"
  >{{ text }}</time>
  <template v-else>
    {{ text }}
  </template>
</template>
