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
