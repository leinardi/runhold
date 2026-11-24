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
  The sheet content every console sheet uses. It composes the vendored SheetContent's parts rather
  than editing it (components/ui is vendored): the vendored close button is a bare icon, unnamed in
  the accessibility tree and 16 px across, under the 44 px target a phone needs (viewports.md).
-->

<script setup lang="ts">
import type { DialogContentEmits, DialogContentProps } from 'reka-ui'
import type { HTMLAttributes } from 'vue'
import { reactiveOmit } from '@vueuse/core'
import { X } from '@lucide/vue'
import { DialogClose, DialogContent, DialogOverlay, DialogPortal, useForwardPropsEmits } from 'reka-ui'
import { useI18n } from 'vue-i18n'
import { sheetVariants, type SheetVariants } from '@/components/ui/sheet'
import { cn } from '@/lib/utils'

interface AppSheetContentProps extends DialogContentProps {
  class?: HTMLAttributes['class']
  side?: SheetVariants['side']
}

defineOptions({
  inheritAttrs: false,
})

const props = defineProps<AppSheetContentProps>()

const emits = defineEmits<DialogContentEmits>()

const delegatedProps = reactiveOmit(props, 'class', 'side')

const forwarded = useForwardPropsEmits(delegatedProps, emits)

const { t } = useI18n()
</script>

<template>
  <DialogPortal>
    <DialogOverlay
      class="fixed inset-0 z-50 bg-[var(--scrim)] data-[state=open]:animate-in data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:fade-in-0"
    />
    <DialogContent
      :class="cn('app-sheet', sheetVariants({ side }), props.class)"
      v-bind="{ ...forwarded, ...$attrs }"
    >
      <slot />

      <DialogClose
        class="app-sheet__close absolute right-4 top-4 rounded-sm opacity-70 ring-offset-background transition-opacity hover:opacity-100 focus:outline-none focus:ring-2 focus:ring-ring focus:ring-offset-2 disabled:pointer-events-none data-[state=open]:bg-secondary"
        :aria-label="t('common.close')"
      >
        <X
          class="w-4 h-4 text-muted-foreground"
          aria-hidden="true"
        />
      </DialogClose>
    </DialogContent>
  </DialogPortal>
</template>

<style scoped>
.app-sheet__close {
  display: inline-flex;
  align-items: center;
  justify-content: center;
}

/* The 44 px target grows around the icon, and the box moves out by the same amount so the icon
   stays where the vendored sheet puts it. */
@media (max-width: 768px) {
  .app-sheet__close {
    top: var(--space-1);
    right: var(--space-1);
    min-width: 44px;
    min-height: 44px;
  }

  /* The target reaches 24 px past the content padding, where a wrapped title (centred on a phone)
     ran under it. Both sides keep the title centred. */
  .app-sheet :deep(h2) {
    padding-inline: var(--space-6);
  }
}
</style>
