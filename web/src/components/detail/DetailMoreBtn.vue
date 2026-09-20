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
  The ⋯ trigger of a detail action bar's overflow menu. Written once because the three detail
  pages that have one need it to look like the ActionBtn row it ends — same secondary variant,
  same 30px height — and an icon-only button needs a name a pointer user can read.

  Rendered inside a <DropdownMenu>: the trigger reaches its root through Reka's context, so the
  page keeps writing the menu itself and only the button lives here.

  The name is a native title, as the UI kit's OverflowMenu writes it and as the card overflow
  buttons already do — not a Reka Tooltip. A TooltipTrigger wrapped around the menu trigger
  registers the button as the *tooltip's* popper anchor, which leaves the menu content anchored
  to nothing: it opens (the page scroll locks behind it) but never appears.

  Deliberately not .act-btn. DetailActionBar's compact sheet dismisses itself on a click inside
  an .act-btn, and this button opens a popover anchored to itself — dismissing the sheet under it
  would leave that menu pointing at an element that no longer exists.
-->

<script setup lang="ts">
import { MoreHorizontal } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import { DropdownMenuTrigger } from '@/components/ui/dropdown-menu'

defineProps<{
  label: string
}>()
</script>

<template>
  <DropdownMenuTrigger as-child>
    <Button
      variant="secondary"
      size="icon-sm"
      class="detail-more-btn"
      :aria-label="label"
      :title="label"
    >
      <MoreHorizontal :size="15" />
    </Button>
  </DropdownMenuTrigger>
</template>

<style scoped>
/*
 * Matches ActionBtn's row height so the bar reads as one line of controls — and wins the same way
 * it does, by repeating the class rather than by `!important`. `size="icon-sm"` emits
 * `.dl-btn-icon.dl-btn-sm`, which is (0,3,0) in Button.vue's own scope, so this needs three.
 */
.detail-more-btn.detail-more-btn.detail-more-btn {
  height: 30px;
  width: 30px;
}
</style>
