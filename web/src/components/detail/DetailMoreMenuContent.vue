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
  The content of a detail action bar's overflow menu (QA-173). On a phone or tablet the menu sits in
  DetailActionBar's Actions sheet, and its content is portalled to the body, outside the sheet: a
  click on an item never bubbles through the sheet's own list, which closes the sheet for the
  buttons it holds. An item opens a confirmation or the runtime panel, and the sheet is a modal over
  the page that would cover either, so a chosen item closes the sheet itself.

  A disabled item is not an action: Reka still delivers its click, and it leaves the sheet open, as
  DetailActionBar does for a blocked button.
-->

<script setup lang="ts">
import DropdownMenuContent from '@/components/ui/dropdown-menu/DropdownMenuContent.vue'
import { useActionSheetDismiss } from '@/components/detail/actionSheet'

const dismissSheet = useActionSheetDismiss()

function closeOnItem(event: MouseEvent) {
  const item = (event.target as HTMLElement | null)?.closest('[role^="menuitem"]')
  if (!item || item.hasAttribute('data-disabled')) return

  dismissSheet()
}
</script>

<template>
  <DropdownMenuContent>
    <!-- The listener is a bubbled click from the items inside, not an affordance of its own:
         keyboard activation of those items produces the same click event. -->
    <!-- eslint-disable-next-line vuejs-accessibility/no-static-element-interactions, vuejs-accessibility/click-events-have-key-events -->
    <div
      class="detail-more-menu"
      @click="closeOnItem"
    >
      <slot />
    </div>
  </DropdownMenuContent>
</template>

<style scoped>
/* Out of the layout: the items stay the menu's own rows. */
.detail-more-menu {
  display: contents;
}
</style>
