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
import { computed, type Component } from 'vue'
import { AlertCircle, Info, CheckCircle } from '@lucide/vue'

const props = defineProps<{
  variant: 'danger' | 'warn' | 'info' | 'ok'
  title: string
  /** The body's hover: the controller's own words, when the body says them in another language. */
  bodyTitle?: string
  icon?: Component
}>()

// fallow-ignore-next-line complexity
const resolvedIcon = computed(() => {
  if (props.icon) return props.icon
  if (props.variant === 'danger' || props.variant === 'warn') return AlertCircle
  if (props.variant === 'info') return Info
  return CheckCircle
})
</script>

<template>
  <div
    class="signal"
    :class="variant"
    :role="variant === 'danger' ? 'alert' : 'status'"
  >
    <span class="si">
      <component
        :is="resolvedIcon"
        :size="16"
      />
    </span>
    <div class="body">
      <div class="st">
        {{ title }}
      </div>
      <div
        v-if="$slots.default"
        class="sb"
        :title="bodyTitle"
      >
        <slot />
      </div>
    </div>
    <div
      v-if="$slots.action"
      class="sa"
    >
      <slot name="action" />
    </div>
  </div>
</template>
