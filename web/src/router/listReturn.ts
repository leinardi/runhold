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

/*
 * A detail page's Back, and the redirect after removing what it showed, return to the list as the
 * operator left it — search, filters and sort included.
 *
 * When the history entry behind the detail page is that list, Back is the browser's own Back: it
 * lands on the entry the list query registry kept current (router/listQuery.ts), restores the
 * scroll position, and leaves no extra entry behind. The browser keeps history state across a
 * reload, so this holds after the detail page was reloaded too. Otherwise — the detail page was
 * opened from a link, or from another detail page — the last URL the list held in this session is
 * pushed, and failing that the bare list.
 */

import type { RouteRecordNameGeneric, Router } from 'vue-router'
import { listQuery } from '@/router/listQuery'

const memories = new WeakMap<Router, Map<RouteRecordNameGeneric, string>>()

// The last URL each list held, fed by the registry after every write and reconcile.
function memoryOf(router: Router): Map<RouteRecordNameGeneric, string> {
  let memory = memories.get(router)
  if (!memory) {
    const urls = new Map<RouteRecordNameGeneric, string>()
    listQuery(router).onListUrl((name, url) => {
      urls.set(name, url)
    })
    memories.set(router, urls)
    memory = urls
  }

  return memory
}

/**
 * Starts remembering the URL each list is left at. Called once where the router is created, so the
 * lists visited before the first detail page are remembered too.
 */
export function rememberListReturns(router: Router): void {
  memoryOf(router)
}

/** Returns to the list route `name` as it was left; `fallbackPath` when nothing is known of it. */
export function returnToList(router: Router, name: RouteRecordNameGeneric, fallbackPath: string): Promise<unknown> {
  const back = router.options.history.state?.back
  if (typeof back === 'string' && router.resolve(back).name === name) {
    router.back()

    return Promise.resolve()
  }

  return router.push(memoryOf(router).get(name) ?? fallbackPath)
}
