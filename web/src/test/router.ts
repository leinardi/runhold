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

import { defineComponent } from 'vue'
import { createMemoryHistory, createRouter, type RouteRecordRaw, type Router } from 'vue-router'
import { routes } from '@/router/routes'

// The application's own route table, so names and paths are the real ones, with every page replaced
// by an empty component: the page under test is mounted directly, and navigating must not load the
// others.
const Blank = defineComponent({ name: 'BlankRoute', render: () => null })

/**
 * A real router over memory history, already standing on url. List pages keep their filters in the
 * URL through the router's history object (router/listQuery.ts), so a mocked useRoute cannot stand
 * in for one: a test mounts the page with this router and reads the address back with urlOf.
 */
export async function routerAt(url: string): Promise<Router> {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: routes.map((route) => ({ ...route, component: Blank }) as RouteRecordRaw),
  })
  await router.push(url)
  await router.isReady()

  return router
}

/** The address the router's history holds now — what the browser's address bar would show. */
export function urlOf(router: Router): string {
  return router.options.history.location
}
