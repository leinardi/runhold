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

import { createRouter, createWebHistory } from 'vue-router'
import { routes } from '@/router/routes'
import { rememberListReturns } from '@/router/listReturn'
import { watchNavigations } from '@/lib/chunkRecovery'

export const router = createRouter({
  history: createWebHistory(),
  routes,
  // A link to the page already showing keeps its scroll: a sidebar link or a toast that resets a
  // list, and the duplicate navigation the list query registry reconciles, both land here with
  // from === to. Filter edits never reach it — they write the URL without navigating.
  scrollBehavior(to, from, saved) {
    if (saved) return saved
    if (to.path === from.path) return false

    return { top: 0 }
  },
})

// Navigation guard following Vue Router 4 best practices (no deprecated next())
router.beforeEach((to) => {
  const name = to.name ? String(to.name) : ''
  const formattedName = name ? name.charAt(0).toUpperCase() + name.slice(1) : ''
  document.title = formattedName ? `Runhold - ${formattedName}` : 'Runhold'
})

// A route's chunk that fails to load is usually one an upgrade replaced: load the route afresh, so
// the operator lands where they were going on the new build.
watchNavigations(router)

// From the start, so a list visited before the first detail page is still the one Back returns to.
rememberListReturns(router)
