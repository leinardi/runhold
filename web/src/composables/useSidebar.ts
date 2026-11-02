/*
 * This file is part of Runhold.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * Runhold is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * Runhold is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
 */

import { ref, watch } from 'vue'
import { useRoute } from 'vue-router'

const collapsed = ref(false)
const mobileOpen = ref(false)

export function useSidebar() {
  function toggle() {
    collapsed.value = !collapsed.value
  }
  function toggleMobile() {
    mobileOpen.value = !mobileOpen.value
  }
  function closeMobile() {
    mobileOpen.value = false
  }
  return { collapsed, mobileOpen, toggle, toggleMobile, closeMobile }
}

/** The id the hamburger's aria-controls names: the phone navigation sheet (MobileNavDrawer). */
export const MOBILE_NAV_ID = 'mobile-nav'

/**
 * Closes the phone navigation when the route changes: a link picked in the drawer has done its job,
 * and leaving the drawer over the page it opened would hide that page (accessibility.md).
 */
export function useCloseMobileOnNavigation() {
  const route = useRoute()
  watch(() => route.fullPath, () => {
    mobileOpen.value = false
  })
}
