<script setup lang="ts">
import { type Component } from 'vue'
import { Button } from '@/components/ui/button'
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip'

defineProps<{
  label: string
  icon?: Component
  primary?: boolean
  danger?: boolean
  disabled?: boolean
  reason?: string
}>()

const emit = defineEmits<{ click: [] }>()
</script>

<template>
  <TooltipProvider>
    <Tooltip :delay-duration="300">
      <TooltipTrigger as-child>
        <span :class="{ 'cursor-not-allowed': disabled }">
          <Button
            :variant="primary ? 'default' : danger ? 'destructive' : 'secondary'"
            size="sm"
            class="act-btn"
            :disabled="disabled"
            @click="!disabled && emit('click')"
          >
            <component v-if="icon" :is="icon" :size="15" />
            {{ label }}
          </Button>
        </span>
      </TooltipTrigger>
      <TooltipContent v-if="disabled && reason">
        <p>{{ reason }}</p>
      </TooltipContent>
    </Tooltip>
  </TooltipProvider>
</template>

<style scoped>
.act-btn { height: 30px !important; padding: 0 var(--space-3) !important; font-size: var(--text-sm) !important; display: inline-flex !important; align-items: center !important; gap: var(--space-1-5) !important; }
</style>
