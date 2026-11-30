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
import BlockedBtn from '@/components/BlockedBtn.vue'

withDefaults(defineProps<{
  label: string
  icon?: Component
  primary?: boolean
  danger?: boolean
  disabled?: boolean
  /** Why the action is refused: its tooltip and accessible description, only while it is refused. */
  reason?: string
  /**
   * How much room the button takes. `default` is the design system's 34px `.btn`; `sm` is the 28px
   * caption-sized row a page head uses, where the button sits beside a heading rather than in a row
   * of its peers. Named as the design system and the Button primitive name it (buttons.css `.sm`),
   * and deliberately not "compact", which everywhere else in this family — `useIsCompact`,
   * `DetailActionBar`'s compact sheet — means the narrow viewport, where these buttons get taller.
   */
  size?: 'default' | 'sm'
  /** A native tooltip for an action that is available — a reason is for one that is not. */
  title?: string
  /** Open the refusal's tip leftward from the right edge, for a button near the page's right side. */
  tipEnd?: boolean
  /** Open it rightward from the left edge, for a button the row can wrap to the page's left side. */
  tipStart?: boolean
}>(), {
  icon: undefined,
  reason: undefined,
  title: undefined,
  size: 'default',
})

// The event goes out with the click, as a primitive's would: a Reka trigger wrapped around this
// button (as-child) reads it to decide whether the click opens its menu.
const emit = defineEmits<{ click: [event: MouseEvent] }>()
</script>

<template>
  <BlockedBtn
    v-if="disabled && reason"
    v-slot="{ describedBy }"
    :reason="reason"
    :tip-end="tipEnd"
    :tip-start="tipStart"
  >
    <Button
      :variant="primary ? 'default' : danger ? 'destructive' : 'secondary'"
      size="sm"
      class="act-btn"
      :class="{ 'act-btn--sm': size === 'sm' }"
      aria-disabled="true"
      :aria-describedby="describedBy"
    >
      <component
        :is="icon"
        v-if="icon"
        :size="15"
      />
      {{ label }}
    </Button>
  </BlockedBtn>
  <Button
    v-else
    :variant="primary ? 'default' : danger ? 'destructive' : 'secondary'"
    size="sm"
    class="act-btn"
    :class="{ 'act-btn--sm': size === 'sm' }"
    :title="title"
    :aria-disabled="disabled || undefined"
    @click="!disabled && emit('click', $event)"
  >
    <component
      :is="icon"
      v-if="icon"
      :size="15"
    />
    {{ label }}
  </Button>
</template>

<style scoped>
/*
 * The button's own shape, over the primitive's. The class is written twice on purpose: Button.vue's
 * `.dl-btn` and `.dl-btn-sm` are scoped rules too, so a single `.act-btn` would tie with them at
 * (0,2,0) and the winner would be decided by which stylesheet the bundler emitted last. Doubling
 * the class makes it (0,3,0), which beats `.dl-btn-sm` and `.dl-btn-icon.dl-btn-sm` alike, and it
 * does so through the cascade rather than through `!important` — which is what the flags this
 * replaces were reaching for, and what no test can catch going wrong, since jsdom resolves no
 * cascade at all.
 */
.act-btn.act-btn {
  height: 34px;
  padding: 0 var(--space-3-5);
  font-size: var(--text-sm);
  display: inline-flex;
  align-items: center;
  gap: var(--space-2);
  white-space: nowrap;
}

.act-btn--sm.act-btn--sm {
  height: 28px;
  padding: 0 var(--space-3);
  font-size: var(--text-caption);
  gap: var(--space-1-5);
}
</style>
