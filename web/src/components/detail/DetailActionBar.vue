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
  The canonical detail action bar. On a wide viewport it is the row of buttons it has always been,
  in the order the page wrote them.

  At <= 768px it becomes what viewports.md's Action bar rule asks for: a bar fixed to the bottom of
  the screen carrying one action, with the rest behind "More actions". A phone's action bar has to
  be reachable without scrolling a long detail page back to the top, and six buttons do not fit
  across a 375px screen without becoming targets too small to hit.

  The overflow opens a bottom sheet rather than a dropdown menu. Two of the three bars that use this
  component end in a dropdown of their own — the rare and destructive actions — and a menu nested
  inside a menu is a composition Reka does not support and an operator cannot navigate. A sheet
  holds them unchanged.
-->

<script setup lang="ts">
import { ref, watchEffect } from 'vue'
import { useI18n } from 'vue-i18n'
import { MoreHorizontal } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import { Sheet, SheetHeader, SheetTitle, SheetTrigger } from '@/components/ui/sheet'
import AppSheetContent from '@/components/AppSheetContent.vue'
import { useIsCompact } from '@/composables/useMediaQuery'
import { keepRuntimePanelFocus } from '@/composables/useRuntimePanel'
import { provideActionSheetDismiss } from '@/components/detail/actionSheet'

// Read by the one global rule that reserves the room the fixed bar covers (styles/main.css).
const FIXED_BAR_BODY_CLASS = 'has-fixed-actionbar'

defineProps<{
  label: string
}>()

const { t } = useI18n()
const isCompact = useIsCompact()
const isOpen = ref(false)

// Every action in the sheet either opens something — the runtime panel, a confirmation — or
// navigates. The sheet has to be gone before that happens: it is a modal that traps focus and sits
// over the page, so a panel opened from a sheet still on screen would be covered by it, with the
// keyboard held in front of it. Closing it must not then hand focus back to the sheet's trigger
// either, when the panel has just taken it (keepRuntimePanelFocus).
//
// Scoped to the action buttons themselves. A page's own overflow menu can be in here too, and its
// trigger opens a popover anchored to itself — closing the sheet under it would leave that menu
// pointing at an element that no longer exists.
//
// A blocked action is not an action: ActionBtn renders those as aria-disabled buttons that still
// receive the click and do nothing, and the tooltip explaining why is a hover affordance a touch
// operator never sees. Dismissing the sheet there would answer a tap with nothing at all.
function closeOnAction(event: MouseEvent) {
  const target = event.target as HTMLElement | null
  if (!target?.closest('.act-btn')) return
  if (target.closest('.act-btn[aria-disabled="true"]')) return

  isOpen.value = false
}

// A page's overflow menu renders its items outside the sheet, so they close it through this instead
// (DetailMoreMenuContent).
provideActionSheetDismiss(() => {
  isOpen.value = false
})

// The bar floats over the page, so the page has to end above it rather than under it. The room is
// reserved by a class on <body> rather than by a spacer element: this component renders inside the
// detail pages' sticky header band, so a spacer here would open a gap under the header instead of
// at the end of the content it is meant to clear.
watchEffect((onCleanup) => {
  if (!isCompact.value) return

  document.body.classList.add(FIXED_BAR_BODY_CLASS)
  onCleanup(() => document.body.classList.remove(FIXED_BAR_BODY_CLASS))
})
</script>

<template>
  <div
    v-if="!isCompact"
    class="detail-actionbar"
    role="toolbar"
    :aria-label="label"
  >
    <slot />
  </div>

  <template v-else>
    <!-- Teleported to the body because the detail pages put this bar inside their sticky header
         band, and that band carries a backdrop-filter — which makes it the containing block for any
         fixed descendant, so a bar left in place would pin itself to the header rather than to the
         screen. The spacer below stays in the page, where the room it reserves is needed. -->
    <Teleport to="body">
      <div
        class="detail-actionbar detail-actionbar--fixed"
        role="toolbar"
        :aria-label="label"
      >
        <!-- Only a safe action is exposed here, named by the page through this slot. A bar pinned
             above the thumb is the easiest thing on the screen to press by accident, which is the
             wrong property for anything that restarts or removes something.
             The page repeats that one action rather than moving it into the slot, because the slot
             renders in a fixed position and moving it would reorder the wide bar — a layout this
             change has no business touching. -->
        <slot name="primary" />

        <Sheet v-model:open="isOpen">
          <SheetTrigger as-child>
            <Button
              variant="secondary"
              size="sm"
              class="detail-actionbar__more"
            >
              <MoreHorizontal :size="15" />
              {{ t('detail.actions.more') }}
            </Button>
          </SheetTrigger>
          <AppSheetContent
            side="bottom"
            class="detail-actionsheet"
            @close-auto-focus="keepRuntimePanelFocus"
          >
            <SheetHeader>
              <SheetTitle>{{ label }}</SheetTitle>
            </SheetHeader>
            <!-- The listener is a bubbled click from the buttons inside, not an affordance of its
                 own: keyboard activation of those buttons produces the same click event. -->
            <!-- eslint-disable-next-line vuejs-accessibility/no-static-element-interactions, vuejs-accessibility/click-events-have-key-events -->
            <div
              class="detail-actionsheet__list"
              @click="closeOnAction"
            >
              <slot />
            </div>
          </AppSheetContent>
        </Sheet>
      </div>
    </Teleport>
  </template>
</template>

<style scoped>
.detail-actionbar--fixed {
  position: fixed;
  left: 0;
  right: 0;
  bottom: 0;
  z-index: var(--z-sticky);
  display: flex;
  align-items: center;
  gap: var(--space-2);
  padding: var(--space-2-5) var(--space-3-5);
  /* The safe-area inset keeps the bar clear of a phone's home indicator. */
  padding-bottom: calc(var(--space-2-5) + env(safe-area-inset-bottom, 0px));
  background: var(--surface-1);
  border-top: 1px solid var(--border-default);
  box-shadow: var(--shadow-pop);
}

/* Both children share the width: one tap target each, neither of them narrow. */
.detail-actionbar--fixed :deep(.act-btn),
.detail-actionbar__more {
  flex: 1 1 0;
  min-height: 44px;
  justify-content: center;
}

/* A page writes its primary safe action twice: once in the bar it has always had, once in the
   #primary slot the fixed bar shows. The wide copy adds nothing to the sheet, where the fixed bar
   above it is already showing that action — so it is marked and hidden here rather than announced
   twice. display: contents on the wide viewport keeps the wrapper out of the layout entirely. */
.detail-actionbar :deep(.detail-actionbar__wide-copy) {
  display: contents;
}

.detail-actionsheet__list :deep(.detail-actionbar__wide-copy) {
  display: none;
}

/* Full-width rows in the sheet: a stacked list is what a phone can hit, and it keeps a page's own
   overflow menu (the ⋯ of rare and destructive actions) working as it does on desktop. */
.detail-actionsheet__list {
  display: flex;
  flex-direction: column;
  align-items: stretch;
  gap: var(--space-2);
  padding-top: var(--space-3);
  padding-bottom: env(safe-area-inset-bottom, 0px);
}

.detail-actionsheet__list :deep(.act-btn) {
  width: 100%;
  min-height: 44px;
  justify-content: flex-start;
}
</style>
