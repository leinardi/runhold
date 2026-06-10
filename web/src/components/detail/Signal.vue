<script setup lang="ts">
import { computed, type Component } from 'vue'
import { AlertCircle, Info, CheckCircle } from '@lucide/vue'

const props = defineProps<{
  variant: 'danger' | 'warn' | 'info' | 'ok'
  title: string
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
  <div class="signal" :class="variant" :role="variant === 'danger' ? 'alert' : 'status'">
    <span class="si">
      <component :is="resolvedIcon" :size="16" />
    </span>
    <div class="body">
      <div class="st">{{ title }}</div>
      <div v-if="$slots.default" class="sb"><slot /></div>
    </div>
    <div v-if="$slots.action" class="sa"><slot name="action" /></div>
  </div>
</template>
