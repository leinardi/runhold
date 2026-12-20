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

import { toast } from 'vue-sonner'
import type { Router } from 'vue-router'

import { i18n } from '@/i18n'
import { catalogsPending, isCatalogError } from '@/i18n/localeSwitch'

// After an upgrade, a tab still running the previous build asks for chunks the new one does not
// have. Loading the page again fetches the new index.html and the chunks it names, so that is the
// recovery. But a chunk can also be missing from the build it was asked of — a broken deployment,
// a proxy serving a stale index — and then every reload fails the same way. The stamp in
// sessionStorage outlives the reload, so the second failure inside the window is shown instead of
// navigated, and a missing chunk can never loop the tab.
const STAMP_KEY = 'runhold.staleChunkRecovery'
const RECOVERY_WINDOW_MS = 30_000
const TOAST_ID = 'stale-chunk'

// A navigation already started from this page: anything failing after it is the old page dying.
let navigating = false

// The route a client-side navigation is resolving, while it is: the place a stale chunk was being
// loaded for, which the URL bar does not show yet.
let pendingTarget: string | null = null

// Storage that cannot be read reads as no stamp; writing one then fails too, and that refuses the
// navigation (see stamp).
function readStamp(): number | null {
  try {
    const raw = window.sessionStorage.getItem(STAMP_KEY)
    const value = raw === null ? Number.NaN : Number(raw)

    return Number.isFinite(value) ? value : null
  } catch {
    return null
  }
}

// A stamp in the future is a clock that moved back, not a recovery in progress, so it does not hold
// recovery off for longer than the window.
function recentlyRecovered(now: number): boolean {
  const stamp = readStamp()

  return stamp !== null && stamp <= now && now - stamp < RECOVERY_WINDOW_MS
}

// Writes the stamp before navigating, and reports whether it could: without it a reload would not
// know it is the second attempt, so a tab whose storage refuses writes is told rather than looped.
function stamp(now: number): boolean {
  try {
    window.sessionStorage.setItem(STAMP_KEY, String(now))

    return window.sessionStorage.getItem(STAMP_KEY) === String(now)
  } catch {
    return false
  }
}

function showReloadToast(): void {
  // Named `t` like everywhere else in the app: the i18n tooling reads that call shape.
  const t = i18n.global.t

  // One toast however many chunks fail: a fixed id updates the toast already showing.
  toast.error(t('toast.staleChunk'), { id: TOAST_ID, duration: Number.POSITIVE_INFINITY })
}

function navigate(target: string): void {
  const here = window.location.pathname + window.location.search + window.location.hash
  if (target === window.location.href || target === here) window.location.reload()
  else window.location.assign(target)
}

/**
 * recoverFromStaleChunk answers a chunk that failed to load by loading target afresh — the page the
 * operator is on, or the route being navigated to — at most once per recovery window across page
 * loads. Inside the window it navigates nowhere and shows a toast asking for a reload. It returns
 * whether it navigated.
 */
export function recoverFromStaleChunk(target: string): boolean {
  if (navigating) return true

  const now = Date.now()
  if (recentlyRecovered(now) || !stamp(now)) {
    showReloadToast()

    return false
  }

  navigating = true
  navigate(target)

  return true
}

// The messages a failed dynamic import rejects with in Chromium, WebKit and Firefox, and the one
// Vite's preload helper throws for a stylesheet.
const CHUNK_ERROR_PATTERNS = [
  'Failed to fetch dynamically imported module',
  'Importing a module script failed',
  'error loading dynamically imported module',
  'Unable to preload CSS',
]

export function isChunkLoadError(error: unknown): boolean {
  const message = error instanceof Error ? error.message : String(error)

  return CHUNK_ERROR_PATTERNS.some((pattern) => message.includes(pattern))
}

/**
 * watchNavigations follows the router's navigations, so a stale chunk met while one resolves loads
 * the route being navigated to rather than the page being left. Vite reports a failed route-chunk
 * import as a preload error before the router sees the rejection, and with history routing the URL
 * still names the old page at that point.
 */
export function watchNavigations(router: Router): void {
  router.beforeEach((to) => {
    pendingTarget = to.fullPath
  })
  router.afterEach(() => {
    pendingTarget = null
  })
  router.onError((error, to) => {
    pendingTarget = null
    if (isChunkLoadError(error)) recoverFromStaleChunk(to.fullPath)
  })
}

/**
 * onPreloadError answers Vite's vite:preloadError: a chunk the server no longer has is a page from
 * an older build. Preventing the default only when a fresh load is under way keeps the error, and
 * the toast beside it, for the case where loading again would not help.
 *
 * A language's catalog is a chunk too, but losing one never costs the page: localeSwitch.ts keeps the
 * console in the language it has and offers the rest. Vite reports the failure before that module's
 * import rejects, so while a catalog is on its way the answer waits one task to learn whose failure
 * it is.
 */
export function onPreloadError(event: Event): void {
  const target = pendingTarget ?? window.location.href
  if (catalogsPending()) {
    const { payload } = event as Event & { payload?: unknown }
    setTimeout(() => {
      if (!isCatalogError(payload)) recoverFromStaleChunk(target)
    })

    return
  }
  if (recoverFromStaleChunk(target)) event.preventDefault()
}
