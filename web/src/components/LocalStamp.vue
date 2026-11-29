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
  LocalStamp — an absolute timestamp to the minute (YYYY-MM-DD HH:MM) in the viewer's timezone in a
  <time>, with the full form, zone named, on hover. RelTime's counterpart for a record column, such
  as a run history, where times are compared down the column rather than read as ages.
-->

<script setup lang="ts">
import { computed } from 'vue'
import { formatDateTimeWithZone, formatLocalStamp } from '@/composables/useTimeFormat'

const props = defineProps<{
  value: string | number | Date | null | undefined
}>()

const valid = computed(() => props.value != null && props.value !== '' && !Number.isNaN(new Date(props.value).getTime()))
</script>

<template>
  <time
    v-if="valid"
    class="reltime"
    :datetime="new Date(value!).toISOString()"
    :title="formatDateTimeWithZone(value!)"
  >{{ formatLocalStamp(value) }}</time>
  <span
    v-else
    class="reltime"
  >—</span>
</template>
