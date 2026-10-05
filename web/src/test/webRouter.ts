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

// Web history over jsdom, for the tests of the list query registry and the detail pages' return to
// their list. Memory history (test/router.ts) is enough for a page test, but it keeps no position in
// its state, and the registry binds every write to the history entry's position.

import { createApp, defineComponent, effectScope, type App, type EffectScope } from 'vue'
import { createRouter, createWebHistory, type RouteRecordRaw, type Router } from 'vue-router'
import { routes } from '@/router/routes'

const Blank = defineComponent({ name: 'BlankRoute', render: () => null })

const scopes: EffectScope[] = []

/**
 * A router over web history, installed in an app. With a url it starts a fresh session there;
 * without one it takes over the session jsdom already holds, as a reloaded page does.
 */
export async function bootWebRouter(url?: string): Promise<{ router: Router; app: App }> {
  if (url !== undefined) window.history.replaceState(null, '', url)
  const router = createRouter({
    history: createWebHistory(),
    routes: routes.map((route) => ({ ...route, component: Blank }) as RouteRecordRaw),
  })
  const app = createApp(Blank)
  app.use(router)
  await router.isReady()

  return { router, app }
}

/** Tears a router down so its history listeners do not answer the next test's navigations. */
export function shutDown(router: Router, app: App): void {
  for (const scope of scopes.splice(0)) scope.stop()
  router.options.history.destroy()
  app.unmount()
}

/**
 * A list page's setup, run in the app's context as a page component's would be; leave() is its
 * unmount.
 */
export function mountList<T>(app: App, setup: () => T): { state: T; leave: () => void } {
  const scope = effectScope()
  scopes.push(scope)
  const state = app.runWithContext(() => scope.run(setup)) as T

  return { state, leave: () => scope.stop() }
}

/** What the address bar shows. */
export function address(): string {
  return window.location.pathname + window.location.search
}

/**
 * The registry's writes are coalesced into one microtask; a few turns let it and the router's own
 * promise chains settle without touching timers, which a test may have faked.
 */
export async function ticks(): Promise<void> {
  for (let i = 0; i < 50; i++) await Promise.resolve()
}

/** A promise a test settles when it chooses — a navigation guard held open. */
export function deferred<T = void>(): { promise: Promise<T>; resolve: (value: T) => void } {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((r) => { resolve = r })

  return { promise, resolve }
}
