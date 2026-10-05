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

// Types and pure builders for the handles a test's vi.mock factories close over. Nothing here calls
// vi.mock: mock registration is hoisted per test file, so each file keeps its own factory and builds
// the mutable handle it needs from these, inside its own vi.hoisted block, e.g.
//
//   const { route, router } = await vi.hoisted(async () => {
//     const { routerHandles } = await import('@/test/mocks')
//     return routerHandles()
//   })
//
// Destructure the dynamic import rather than reading a member off it: the dead-code check only sees
// the destructured form as a use of the export.
//
// Only handles whose behaviour every caller wants belong here. A mock with behaviour of its own --
// SettingsPage's reactive route, Topbar's and Sidebar's routes that answer with a fixed name -- stays
// in its own file, where the reason it differs is next to the test that depends on it. The list
// pages mount with a real router instead (test/router.ts): they keep their state in the URL.
//
// A factory that wants a handle per call rather than one shared handle imports these the same way,
// from inside the vi.mock factory itself:
//
//   vi.mock('@/composables/useToast', async () => {
//     const { toastSpies } = await import('@/test/mocks')
//     return { useToast: () => toastSpies() }
//   })

import { vi } from 'vitest'

export interface RouteHandle {
  params: Record<string, string>
  query: Record<string, unknown>
}

export interface RouterHandle {
  push: ReturnType<typeof vi.fn>
  replace: ReturnType<typeof vi.fn>
}

/** A fresh route with empty params and query, and a router whose navigation methods are spies. */
export function routerHandles(): { route: RouteHandle; router: RouterHandle } {
  return {
    route: { params: {}, query: {} },
    router: { push: vi.fn(), replace: vi.fn() },
  }
}

/** Spies standing in for useToast's success and error. */
export function toastSpies(): { success: ReturnType<typeof vi.fn>; error: ReturnType<typeof vi.fn> } {
  return { success: vi.fn(), error: vi.fn() }
}

/**
 * A useJobRun handle whose runJobNow resolves. The resolution is the part worth sharing: runJobNow
 * returns a promise, and a caller that chains .catch() or .finally() on it throws a TypeError
 * against a bare vi.fn(), which returns undefined. Awaiting a real promise also costs the tick
 * flushPromises() is written to expect.
 */
export function jobRunHandle(): { runJobNow: ReturnType<typeof vi.fn> } {
  return { runJobNow: vi.fn().mockResolvedValue(undefined) }
}
