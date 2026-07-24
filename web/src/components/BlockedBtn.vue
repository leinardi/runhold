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
  BlockedBtn — a11y-safe disabled-with-reason control.
  Uses aria-disabled="true" (never disabled) so the control stays in tab order
  and the reason tooltip is reachable by keyboard and screen readers.
  Wraps any button-like element via slot; pass `tipEnd` to anchor the tooltip
  to the control's right edge (pinned Actions columns near right boundary).
-->

<script setup lang="ts">
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip'

const props = withDefaults(defineProps<{
  reason: string
  tipEnd?: boolean
}>(), {
  tipEnd: false,
})
</script>

<template>
  <TooltipProvider :delay-duration="150">
    <Tooltip>
      <TooltipTrigger as-child>
        <span
          class="blocked-btn-wrap"
          tabindex="-1"
        >
          <slot />
        </span>
      </TooltipTrigger>
      <TooltipContent
        :side="'top'"
        :align="props.tipEnd ? 'end' : 'center'"
      >
        {{ props.reason }}
      </TooltipContent>
    </Tooltip>
  </TooltipProvider>
</template>

<style scoped>
.blocked-btn-wrap {
  display: contents;
}
</style>
