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
import { onBeforeUnmount, onMounted, onUpdated, shallowRef, useTemplateRef } from 'vue'

const wrap = useTemplateRef<HTMLDivElement>('wrap')
const showPinShadow = shallowRef(false)
let resizeObserver: ResizeObserver | undefined

function updatePinShadow() {
  const el = wrap.value
  showPinShadow.value = !!el && el.scrollLeft + el.clientWidth < el.scrollWidth - 1
}

onMounted(() => {
  updatePinShadow()
  resizeObserver = new ResizeObserver(updatePinShadow)
  resizeObserver.observe(wrap.value!)
})
onUpdated(updatePinShadow)
onBeforeUnmount(() => resizeObserver?.disconnect())
</script>

<template>
  <div
    ref="wrap"
    class="tbl-wrap"
    :class="{ 'show-pin-shadow': showPinShadow }"
    @scroll="updatePinShadow"
  >
    <slot />
  </div>
</template>
