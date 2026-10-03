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

<!-- One labelled row of the preflight grid. The value is the default slot, so a caller can put a
     link list or a verdict there; `value` covers the plain-text case. -->
<script setup lang="ts">
withDefaults(defineProps<{
  label: string
  value?: string
  mono?: boolean
}>(), {
  value: undefined,
  mono: false,
})
</script>

<template>
  <div class="pf-row">
    <span class="pf-k">{{ label }}</span>
    <span :class="['pf-v', { mono }]"><slot>{{ value }}</slot></span>
  </div>
</template>
