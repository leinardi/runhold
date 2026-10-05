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

import { computed, onScopeDispose, ref, watch, type Ref } from 'vue'
import { useRouter } from 'vue-router'
import { listQuery, type ListQueryParam } from '@/router/listQuery'

export interface QueryParamOptions {
  /** Canonicalises a raw URL value; undefined rejects it, and the fallback applies. */
  parse?: (raw: string) => string | undefined
  /** Write only after this long without a further change — the search box. */
  idleMs?: number
}

/** A parser accepting only the given values: a closed vocabulary such as a sort or a status. */
export function oneOf(values: readonly string[]): (raw: string) => string | undefined {
  return (raw) => (values.includes(raw) ? raw : undefined)
}

/**
 * A list page's state kept under one URL query key: seeded from the query the page arrived with,
 * mirrored back as it changes, and reset when a link names the list again (router/listQuery.ts).
 * The fallback is omitted from the URL.
 */
export function useQueryParam(key: string, fallback: string, options: QueryParamOptions = {}): Ref<string> {
  const registry = listQuery(useRouter())
  const param: ListQueryParam = {
    key,
    fallback,
    parse: options.parse,
    idleMs: options.idleMs,
    value: ref(fallback),
  }

  registry.register(param)
  // Synchronous, so the registry can tell its own reconcile from an edit and so a Clear filters that
  // resets several keys in one tick is coalesced into one write.
  watch(param.value, () => registry.changed(param), { flush: 'sync' })
  onScopeDispose(() => registry.unregister(param))

  return param.value
}

/**
 * Runs a reset of several keys — Clear filters — as one write, at once rather than after the search
 * box's idle delay, and on the budget the registry keeps for it.
 */
export function useQueryReset(): (run: () => void) => void {
  const registry = listQuery(useRouter())

  return (run) => registry.clearing(run)
}

/**
 * A boolean toggle kept in the URL as key=1, absent while off. A parse returning undefined turns a
 * 1 the URL carries off, for a toggle that does not apply where the URL points.
 */
export function useQueryFlag(key: string, parse?: (raw: string) => string | undefined): Ref<boolean> {
  const raw = useQueryParam(key, '', {
    parse: (value) => (value === '1' && (!parse || parse(value) !== undefined) ? '1' : undefined),
  })

  return computed({
    get: () => raw.value === '1',
    set: (on: boolean) => {
      raw.value = on ? '1' : ''
    },
  })
}
