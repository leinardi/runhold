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
  RelTime — relative timestamp with absolute form on hover.
  Renders a <time> element: relative text (e.g. "4m ago") as visible content,
  absolute ISO in dateTime, full locale string in title for hover/SR.
  Class .reltime from tables.css shows cursor:help when title is present.
-->

<script setup lang="ts">
import { computed } from 'vue'
import { formatDateTimeWithZone, useRelativeTime } from '@/composables/useTimeFormat'

const props = defineProps<{
  value: string | number | Date | null | undefined
  /** Count an age under a minute in seconds ("40s ago") rather than "now". */
  seconds?: boolean
}>()

const relative = useRelativeTime(() => props.value, { seconds: props.seconds })

const isoString = computed(() => {
  if (!props.value) return ''
  try {
    return new Date(props.value).toISOString()
  }
  catch {
    return ''
  }
})

const absolute = computed(() => {
  if (!props.value) return ''
  return formatDateTimeWithZone(props.value)
})
</script>

<template>
  <time
    v-if="value"
    class="reltime"
    :datetime="isoString"
    :title="absolute"
  >{{ relative }}</time>
  <span
    v-else
    class="reltime"
  >—</span>
</template>
