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

<!-- A live container's health-check verdict, as Docker reports it: the same pill on a container,
     a workload card and a workload's detail header. Absent, not blank, without a check. -->
<script setup lang="ts">
import { computed } from 'vue'

const props = defineProps<{
  health: string | null | undefined
}>()

const tone = computed(() => {
  if (props.health === 'healthy') return 'ok'
  if (props.health === 'starting') return 'info'

  return 'warn'
})
</script>

<template>
  <span
    v-if="health"
    class="health-pill"
    :class="tone"
  >
    {{ health }}
  </span>
</template>
