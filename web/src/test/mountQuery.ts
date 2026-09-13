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

// VueQueryPlugin is imported here and nowhere else in the test helpers, so a test file that mocks
// @tanstack/vue-query wholesale can use mount.ts without ever loading the real library.
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query'
import type { Component } from 'vue'
import type { VueWrapper } from '@vue/test-utils'
import { mountTracked, type MountOptions } from '@/test/mount'

/** A query client that fails fast: a test asserting an error state must not wait out retries. */
export function makeQueryClient(): QueryClient {
  return new QueryClient({ defaultOptions: { queries: { retry: false } } })
}

export interface QueryMountOptions extends MountOptions {
  /** The client to install; a fresh makeQueryClient() when omitted. */
  queryClient?: QueryClient
  /** Seeds the client's cache before the component mounts. */
  seedCache?: (queryClient: QueryClient) => void
}

/** Mounts component with the test i18n instance and a real VueQueryPlugin. */
export function mountWithQuery(component: Component, options: QueryMountOptions = {}): VueWrapper {
  const queryClient = options.queryClient ?? makeQueryClient()
  options.seedCache?.(queryClient)

  return mountTracked(component, options, [[VueQueryPlugin, { queryClient }]])
}
