<!--
  This file is part of Runhold.

  Copyright (c) 2026 Roberto Leinardi

  Runhold is free software: you can redistribute it and/or modify
  it under the terms of the GNU General Public License as published by
  the Free Software Foundation, either version 3 of the License, or
  (at your option) any later version.

  Runhold is distributed in the hope that it will be useful,
  but WITHOUT ANY WARRANTY; without even the implied warranty of
  MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
  GNU General Public License for more details.

  You should have received a copy of the GNU General Public License
  along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
-->

<script setup lang="ts">
// One icon action in a list card's footer: the design system's .cardact. A refused action keeps its
// place and says why through BlockedBtn; an available one names itself in its native tooltip.
import { nextTick, useTemplateRef, watch, type Component, type ComponentPublicInstance } from 'vue'
import { Button } from '@/components/ui/button'
import BlockedBtn from '@/components/BlockedBtn.vue'
import { focusFirst, isFocusLost } from '@/composables/useFocusReturn'

const props = withDefaults(defineProps<{
  label: string
  icon: Component
  blocked?: boolean
  /** Why the action is refused, shown only while it is. */
  reason?: string
  /** The available action's native tooltip, when it says more than its label. */
  title?: string
}>(), {
  blocked: false,
  reason: undefined,
  title: undefined,
})

const emit = defineEmits<{ click: [event: MouseEvent] }>()

// Blocking swaps the live button for another element, and focus would drop on body with the old one:
// a Restart the rollout it started has just blocked (QA-180). Focus goes to the card's own overflow
// trigger, the control still live beside it. Read before the swap renders, while the old button is
// still in the document.
const live = useTemplateRef<ComponentPublicInstance>('live')
watch(() => props.blocked, (blocked) => {
  const el = live.value?.$el as Element | undefined
  if (!blocked || !el?.contains(document.activeElement)) return
  const card = el.closest('[data-shortcut-row]')
  void nextTick(() => {
    if (isFocusLost()) focusFirst(() => card?.querySelector('[aria-haspopup="menu"]'))
  })
})
</script>

<template>
  <BlockedBtn
    v-if="props.blocked"
    v-slot="{ describedBy }"
    :reason="props.reason"
  >
    <Button
      variant="card-action"
      aria-disabled="true"
      :aria-describedby="describedBy"
      :aria-label="props.label"
    >
      <component
        :is="props.icon"
        :size="16"
      />
    </Button>
  </BlockedBtn>
  <Button
    v-else
    ref="live"
    variant="card-action"
    :aria-label="props.label"
    :title="props.title ?? props.label"
    @click="emit('click', $event)"
  >
    <component
      :is="props.icon"
      :size="16"
    />
  </Button>
</template>
