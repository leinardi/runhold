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
 * The list pages' query registry: search, facets and sort mirrored into the address bar, so Back,
 * reload and a shared link restore the view.
 *
 * The URL is written synchronously through the router's own history object
 * (router.options.history.replace), never through a router navigation. A navigation per keystroke
 * would run every guard, could be cancelled by — or cancel — a real navigation the operator started,
 * and would push the page through the scroll behaviour on every chip click. Writing through the
 * history object still keeps vue-router's bookkeeping right: its push builds the next entry's
 * `back` from the same object, so the entry Back returns to carries what was written here.
 *
 * The consequence: on a list page router.currentRoute.query keeps the query the page ARRIVED with.
 * Only this layer reads it, and only on arrival and on reconcile. Nothing else on a list page may
 * treat the route's query as the page's state.
 *
 * Three rules keep the writes safe:
 *
 * - A write is bound to its history entry. It happens only while the entry the page owns is still
 *   the current one: the same history position, and the address the registry last wrote. popstate
 *   updates both before any listener runs, so a timer firing during a delayed Back — to the same
 *   path or not — cannot write into the destination entry.
 * - Nothing is written while a navigation is in flight. beforeEach first flushes what is queued
 *   when the page's entry is still current (a push or replace, not a popstate), so a search typed
 *   just before clicking a card lands in the entry Back returns to; afterEach lifts the suspension.
 * - Browsers rate-limit history writes (WebKit: 100 per 30 s, shared with the router's own, and
 *   past it vue-router falls back to a full page load). The registry spends at most 40 per rolling
 *   30 s: 30 ordinary, and 10 reserved for Clear filters, reconciling and the flush before leaving.
 *
 * afterEach also reconciles. Because the router's route is stale on a list page, a link to what the
 * router thinks is the current location is rejected as a duplicate before any guard runs — but
 * afterEach still sees it. So a sidebar link, a shortcut, the palette or a toast that names the list
 * resets it to what it names, even when it is the page already showing, with nothing wired at the
 * call site.
 */

import {
  isNavigationFailure,
  NavigationFailureType,
  type LocationQuery,
  type LocationQueryRaw,
  type NavigationFailure,
  type RouteLocationNormalized,
  type RouteRecordNameGeneric,
  type Router,
} from 'vue-router'
import type { Ref } from 'vue'

/** One query key a list page keeps in the URL. */
export interface ListQueryParam {
  key: string
  /** The value the key takes when absent, and is omitted from the URL at. */
  fallback: string
  /** Canonicalises a raw value; undefined rejects it, and the fallback applies. */
  parse?: (raw: string) => string | undefined
  /** Write only after this long without a further change, instead of at once — the search box. */
  idleMs?: number
  value: Ref<string>
}

/** Told the URL a list page's entry holds, after every write and reconcile. */
export type ListUrlListener = (name: RouteRecordNameGeneric, url: string) => void

export interface ListQueryRegistry {
  /** Seeds the param from the route the page arrived on and starts mirroring it. */
  register(param: ListQueryParam): void
  unregister(param: ListQueryParam): void
  /** The param's value changed; schedules the write its kind allows. */
  changed(param: ListQueryParam): void
  /** Runs a reset of several keys — Clear filters — as one immediate write on the reserved budget. */
  clearing(run: () => void): void
  onListUrl(listener: ListUrlListener): () => void
}

// Clearing, reconciling and the flush before leaving draw on the reserved part of the budget, so an
// operator who has typed through the ordinary part can still clear the bar or open a card and have
// it land.
type WriteKind = 'ordinary' | 'reserved'

const WINDOW_MS = 30_000
const ORDINARY_LIMIT = 30
const TOTAL_LIMIT = 40

interface Owner {
  name: RouteRecordNameGeneric
  path: string
  position: unknown
  written: string
  params: ListQueryParam[]
}

function firstValue(raw: LocationQuery[string] | undefined): string | undefined {
  const value = Array.isArray(raw) ? raw[0] : raw

  return typeof value === 'string' ? value : undefined
}

function valueFrom(param: ListQueryParam, query: LocationQuery): string {
  const raw = firstValue(query[param.key])
  if (raw === undefined) return param.fallback

  return param.parse ? (param.parse(raw) ?? param.fallback) : raw
}

// A plain boolean rather than isNavigationFailure's type guard, which would narrow the failure to
// nothing on the path that goes on to inspect it.
function wasCancelled(failure: NavigationFailure | void | undefined): boolean {
  return isNavigationFailure(failure, NavigationFailureType.cancelled)
}

const registries = new WeakMap<Router, ListQueryRegistry>()

/** The router's registry, created with its guards on first use. */
export function listQuery(router: Router): ListQueryRegistry {
  let registry = registries.get(router)
  if (!registry) {
    registry = createRegistry(router)
    registries.set(router, registry)
  }

  return registry
}

function createRegistry(router: Router): ListQueryRegistry {
  const history = router.options.history
  const listeners = new Set<ListUrlListener>()
  // When each write the window still counts happened, oldest first.
  const stamps: number[] = []
  let owner: Owner | undefined
  let suspended = false
  let reconciling = false
  let resetting = false
  let queued: WriteKind | null = null
  let flushScheduled = false
  let idleTimer: ReturnType<typeof setTimeout> | undefined
  let trailingTimer: ReturnType<typeof setTimeout> | undefined

  function entryCurrent(): boolean {
    return owner !== undefined
      && history.location === owner.written
      && history.state?.position === owner.position
  }

  function dropQueue() {
    clearTimeout(idleTimer)
    clearTimeout(trailingTimer)
    idleTimer = undefined
    trailingTimer = undefined
    queued = null
  }

  function report() {
    if (!owner) return
    for (const listener of listeners) listener(owner.name, owner.written)
  }

  // The page's path, every param that is not at its fallback, then whatever keys the URL carries
  // that the page does not own — so a key some other layer put there survives a filter change.
  function urlFor(o: Owner): string {
    const current = router.resolve(history.location)
    const owned = new Set(o.params.map((param) => param.key))
    const query: LocationQueryRaw = {}
    for (const param of o.params) {
      if (param.value.value !== param.fallback) query[param.key] = param.value.value
    }
    for (const [key, value] of Object.entries(current.query)) {
      if (!owned.has(key)) query[key] = value
    }

    return router.resolve({ path: o.path, query, hash: current.hash }).fullPath
  }

  function write(o: Owner, now: number) {
    queued = null
    clearTimeout(idleTimer)
    clearTimeout(trailingTimer)
    idleTimer = undefined
    trailingTimer = undefined

    const url = urlFor(o)
    if (url !== history.location) {
      history.replace(url)
      stamps.push(now)
    }
    o.written = url
    report()
  }

  // Writes what is queued if every precondition holds. Otherwise it stays queued: a suspension is
  // lifted by afterEach, an exhausted budget by the trailing timer, and an entry that is not the
  // page's any more by the reconcile that follows when the page is navigated back to.
  function attempt() {
    if (!queued || !owner || suspended || !entryCurrent()) return

    const now = Date.now()
    while (stamps.length > 0 && (stamps[0] as number) <= now - WINDOW_MS) stamps.shift()

    const limit = queued === 'reserved' ? TOTAL_LIMIT : ORDINARY_LIMIT
    if (stamps.length >= limit) {
      // One trailing write, for when enough of the window has aged out: the URL is a function of
      // state, so every change made meanwhile lands in it.
      if (trailingTimer === undefined) {
        const freedAt = (stamps[stamps.length - limit] as number) + WINDOW_MS
        trailingTimer = setTimeout(() => {
          trailingTimer = undefined
          attempt()
        }, Math.max(0, freedAt - now))
      }

      return
    }

    write(owner, now)
  }

  // Changes made in the same tick — Clear filters resetting search, facets and the run scope — are
  // one write, not one per key.
  function request(kind: WriteKind) {
    if (queued !== 'reserved') queued = kind
    if (flushScheduled) return

    flushScheduled = true
    void Promise.resolve().then(() => {
      flushScheduled = false
      attempt()
    })
  }

  function reconcile(o: Owner, to: RouteLocationNormalized) {
    dropQueue()
    o.path = to.path
    o.position = history.state?.position
    o.written = history.location
    reconciling = true
    try {
      for (const param of o.params) param.value.value = valueFrom(param, to.query)
    } finally {
      reconciling = false
    }
    // Explicitly, so a reset or a canonicalised value reaches the address bar even when no ref
    // changed: a link that names the bare list must leave a bare URL behind it.
    queued = 'reserved'
    attempt()
    report()
  }

  router.beforeEach((to) => {
    const onOwnEntry = owner !== undefined && entryCurrent()
    if (onOwnEntry) {
      if (idleTimer !== undefined) {
        clearTimeout(idleTimer)
        idleTimer = undefined
        queued ??= 'ordinary'
      }
      if (queued) {
        queued = 'reserved'
        attempt()
      }
    }
    suspended = true

    // A link naming exactly what the address bar already shows — the bare list after its filters
    // were cleared — is not a duplicate to the router, whose route still holds the arrival query.
    // Pushed, it would add an entry identical to the current one, and the next Back would seem to
    // do nothing; replacing the entry still resets the page through the reconcile in afterEach.
    // Back and Forward never match, as popstate has already moved the entry, and the redirected
    // navigation is let through, or this would redirect it again.
    if (onOwnEntry && !to.redirectedFrom && to.fullPath === history.location) {
      return { path: to.path, query: to.query, hash: to.hash, replace: true }
    }

    return undefined
  })

  router.afterEach((to, _from, failure?: NavigationFailure | void) => {
    // A cancelled navigation was superseded by a newer one, still in flight: that one's afterEach
    // lifts the suspension.
    if (wasCancelled(failure)) return

    suspended = false
    if (!owner) return

    const landed = !failure || isNavigationFailure(failure, NavigationFailureType.duplicated)
    if (landed && to.name === owner.name) {
      reconcile(owner, to)

      return
    }
    if (!failure) {
      // The page is being left; its unmount releases the registry.
      dropQueue()

      return
    }

    // Aborted or cancelled: the page stays, so what it holds is written if its entry is current.
    queued = 'reserved'
    attempt()
  })

  // A guard that throws ends the navigation without afterEach, which would leave every later write
  // suspended. Registering a handler stops the router from logging the error itself, so it is
  // logged here.
  router.onError((error) => {
    suspended = false
    console.error(error)
    attempt()
  })

  return {
    register(param) {
      const route = router.currentRoute.value
      if (!owner || owner.name !== route.name) {
        dropQueue()
        owner = {
          name: route.name,
          path: route.path,
          position: history.state?.position,
          written: history.location,
          params: [],
        }
      }
      param.value.value = valueFrom(param, route.query)
      owner.params.push(param)
      // Canonicalises what the page arrived with: an alias, an invalid value or a fallback spelled
      // out leaves the address bar as the state it produced.
      request('reserved')
    },

    unregister(param) {
      const index = owner?.params.indexOf(param) ?? -1
      if (!owner || index < 0) return

      owner.params.splice(index, 1)
      if (owner.params.length === 0) {
        owner = undefined
        dropQueue()
      }
    },

    changed(param) {
      if (reconciling || resetting || !owner?.params.includes(param)) return

      if (param.idleMs) {
        // A typed word is one write, not one per letter.
        clearTimeout(idleTimer)
        idleTimer = setTimeout(() => {
          idleTimer = undefined
          request('ordinary')
        }, param.idleMs)

        return
      }
      request('ordinary')
    },

    clearing(run) {
      resetting = true
      try {
        run()
      } finally {
        resetting = false
      }
      request('reserved')
    },

    onListUrl(listener) {
      listeners.add(listener)

      return () => listeners.delete(listener)
    },
  }
}
