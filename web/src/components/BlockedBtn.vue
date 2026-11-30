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
// A blocked action and the reason it is blocked, as the design system's BlockedBtn renders them: the
// reason is always in the DOM as role="tooltip", shown on hover and on focus within, and the slotted
// control points at it through aria-describedby (bind the describedBy slot prop). The control
// carries aria-disabled, never disabled, so it stays focusable and the reason reachable by keyboard.
import { useId } from 'vue'

const props = withDefaults(defineProps<{
  /** No reason, no tip: a gate that blocks without saying why still renders the control. */
  reason?: string
  /** Open the tip leftward from the control's right edge, for controls near a right boundary. */
  tipEnd?: boolean
  /** Open the tip rightward from the control's left edge, for controls that can sit at a left boundary. */
  tipStart?: boolean
}>(), {
  reason: undefined,
  tipEnd: false,
  tipStart: false,
})

const tipId = useId()
</script>

<template>
  <span
    class="has-tip"
    :class="{ 'tip-end': props.tipEnd, 'tip-start': props.tipStart }"
  >
    <slot :described-by="props.reason ? tipId : undefined" />
    <span
      v-if="props.reason"
      :id="tipId"
      class="tip"
      role="tooltip"
    >{{ props.reason }}</span>
  </span>
</template>
