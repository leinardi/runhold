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

import { watch, toValue, type MaybeRefOrGetter } from 'vue'
import { useRoute, useRouter } from 'vue-router'

// Command-palette / notifier deep links land on a query param (`?confirm=restart`,
// `?runtime=logs`, `?preview=prune`) that must open the same dialog/drawer/panel the page's own
// action bar would open — never execute directly (command-search.md Palette Safety). Once
// consumed, the param is stripped so back/refresh doesn't re-trigger it.
export function useConfirmDeepLink() {
  const route = useRoute()
  const router = useRouter()

  function watchQueryAction<T>(
    paramName: string,
    parse: (raw: string) => T | null,
    ready: MaybeRefOrGetter<boolean>,
    onMatch: (value: T) => void,
  ): void {
    watch(
      () => [route.query?.[paramName], toValue(ready)] as const,
      ([raw, isReady]) => {
        if (!isReady || typeof raw !== 'string') return
        const parsed = parse(raw)
        if (parsed !== null) onMatch(parsed)
        const rest = { ...route.query }
        delete rest[paramName]
        void router.replace({ query: rest })
      },
      { immediate: true },
    )
  }

  return { watchQueryAction }
}
