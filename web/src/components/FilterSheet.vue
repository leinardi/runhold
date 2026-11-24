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
  Filter chips inline on a wide viewport, behind a "Filters (n)" button on a phone
  (viewports.md: "Filters move into a bottom sheet", "Audit log filters: filter chips collapse into
  a bottom-sheet form on mobile").

  The chips are the caller's own — this holds them, it does not define them, so a page's filters
  read the same in both places and nothing here has to know what any of them mean. Pass them flat,
  with no wrapper: inline they become the filter bar's own flex items, so each one wraps to the next
  row by itself instead of dragging the whole group down with it (ui_kits/console/Workloads.jsx). The count in the
  button is how many are active, because a collapsed filter set that says nothing about itself is
  how an operator ends up staring at a filtered list wondering where the rest went.
-->

<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { SlidersHorizontal } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import { Sheet, SheetHeader, SheetTitle, SheetTrigger } from '@/components/ui/sheet'
import AppSheetContent from '@/components/AppSheetContent.vue'
import { useIsCompact } from '@/composables/useMediaQuery'
import { useSwipeDismiss } from '@/composables/useSwipeDismiss'

withDefaults(defineProps<{
  // What the sheet is called, and the accessible name of the group the chips form.
  label: string
  // How many of the filters this holds are currently narrowing the list. 0 renders no badge.
  activeCount?: number
  // Set by a caller whose chips end the interaction rather than narrow it further — a single chip
  // that clears the filter it names. Without it the caller's own v-if tears the open dialog down
  // from underneath instead of closing it.
  closeOnSelect?: boolean
}>(), { activeCount: 0, closeOnSelect: false })

const { t } = useI18n()
const isCompact = useIsCompact()
const isOpen = ref(false)

function close() {
  isOpen.value = false
}

// "Swipe-down from the top of a full-sheet panel dismisses it" (viewports.md). On the header, not
// the body: the chips inside scroll.
const swipe = useSwipeDismiss(close)
</script>

<template>
  <slot v-if="!isCompact" />

  <template v-else>
    <Sheet v-model:open="isOpen">
      <SheetTrigger as-child>
        <Button
          variant="secondary"
          size="sm"
          class="filtersheet__trigger"
        >
          <SlidersHorizontal :size="15" />
          {{ activeCount > 0
            ? t('common.filters.triggerActive', { count: activeCount })
            : t('common.filters.trigger') }}
        </Button>
      </SheetTrigger>
      <AppSheetContent side="bottom">
        <SheetHeader
          class="filtersheet__header"
          v-on="swipe.handlers"
        >
          <SheetTitle>{{ label }}</SheetTitle>
        </SheetHeader>

        <!-- eslint-disable-next-line vuejs-accessibility/no-static-element-interactions, vuejs-accessibility/click-events-have-key-events -->
        <div
          class="filtersheet__body"
          @click="closeOnSelect && close()"
        >
          <slot />
        </div>

        <!-- Applying is immediate — every chip filters as it is tapped — so this only puts the list
             back in view. Naming it "Done" rather than "Apply" keeps it from implying that nothing
             happened until it was pressed. -->
        <Button
          class="filtersheet__done"
          @click="close"
        >
          {{ t('common.filters.done') }}
        </Button>
      </AppSheetContent>
    </Sheet>
  </template>
</template>

<style scoped>
.filtersheet__trigger {
  min-height: 44px;
}

/* The header is the swipe handle, so it takes the whole pointer sequence rather than scrolling. */
.filtersheet__header {
  touch-action: none;
}

/* Wraps as a row: the callers pass their controls flat, and a phone's width is all this has. */
.filtersheet__body {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-3);
  padding: var(--space-3) 0;
  max-height: 60vh;
  overflow-y: auto;
}

/* The role separator divides controls in the bar; in the sheet they already stack. */
.filtersheet__body :deep(.fb-sep) {
  display: none;
}

.filtersheet__done {
  width: 100%;
  min-height: 44px;
  margin-bottom: env(safe-area-inset-bottom, 0px);
}
</style>
