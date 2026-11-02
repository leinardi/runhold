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
  - The navigation on a phone: the sidebar as a modal sheet from the left (accessibility.md). It is
  - a reka dialog rather than the off-canvas sidebar it replaces, because a dialog is what gives the
  - spec's rules for free: Esc closes it, opening moves focus into it, focus is trapped there and
  - returns to the hamburger, and the page behind is hidden from assistive technology. Closed, it is
  - not rendered at all, so Tab never walks its links off-screen.
  -
  - The vendored Sheet is not used: its close button has no accessible name and its overlay covers
  - the top bar.
  -->
<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { X } from '@lucide/vue'
import { DialogClose, DialogContent, DialogOverlay, DialogPortal, DialogRoot, DialogTitle } from 'reka-ui'
import Sidebar from './Sidebar.vue'
import { MOBILE_NAV_ID, useCloseMobileOnNavigation, useSidebar } from '@/composables/useSidebar'

const { t } = useI18n()
const { mobileOpen, closeMobile } = useSidebar()

useCloseMobileOnNavigation()

// A link to the page already open changes no route, so the route watch alone would leave the sheet
// over the page the reader just picked.
function closeOnLink(event: MouseEvent) {
  if (event.target instanceof Element && event.target.closest('a[href]')) closeMobile()
}
</script>

<template>
  <DialogRoot
    :open="mobileOpen"
    @update:open="(open) => !open && closeMobile()"
  >
    <DialogPortal>
      <DialogOverlay class="mobile-nav__scrim" />
      <DialogContent
        :id="MOBILE_NAV_ID"
        class="mobile-nav"
        :aria-describedby="undefined"
        @click="closeOnLink"
      >
        <DialogTitle class="sr-only">
          {{ t('shell.sidebar.mainLabel') }}
        </DialogTitle>
        <Sidebar />
        <DialogClose
          class="mobile-nav__close"
          :aria-label="t('shell.topbar.closeNav')"
        >
          <X
            :size="18"
            aria-hidden="true"
          />
        </DialogClose>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>

<style scoped>
/* Above every page layer (the sticky detail band, the fixed action bar) but starting below the top
   bar, which stays visible: a tap there is a tap outside, and closes. */
.mobile-nav__scrim {
  position: fixed;
  inset: var(--topbar-h) 0 0;
  z-index: var(--z-overlay);
  background: var(--scrim);
}

.mobile-nav {
  position: fixed;
  top: 0;
  bottom: 0;
  left: 0;
  z-index: var(--z-nav);
  display: flex;
  outline: none;
}

.mobile-nav__close {
  position: absolute;
  top: var(--space-2);
  right: var(--space-2);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 44px;
  min-height: 44px;
  border: none;
  border-radius: var(--radius-md);
  background: none;
  color: var(--fg-muted);
  cursor: pointer;
}

.mobile-nav__close:hover {
  background: var(--surface-3);
  color: var(--fg);
}

.mobile-nav__close:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: -2px;
}
</style>
