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

import { hashKey, partialMatchKey, type QueryKey } from '@tanstack/vue-query'

// The one part of a QueryClient the queue needs. Narrow on purpose: the queue can invalidate and
// nothing else, and a test can hand it a real client or a stub alike.
export interface InvalidationTarget {
  invalidateQueries(filters: { queryKey: QueryKey }): unknown
}

export interface InvalidationQueueOptions {
  /** How long a window stays open after its first key arrives. */
  windowMs: number
}

export interface InvalidationQueue {
  /** Queues key for the current window, opening one if none is open. */
  add(key: QueryKey): void
  /** Invalidates everything queued, now, and closes the window. Safe to call with nothing queued. */
  flush(): void
  /** Drops everything queued without invalidating it. */
  cancel(): void
}

/**
 * createInvalidationQueue batches query invalidations into fixed trailing windows.
 *
 * The browser event stream reports a rollout as a burst — dozens of messages over several seconds,
 * most of them naming the same few query roots. Invalidating on each message re-issues the same
 * controller reads dozens of times, and because invalidateQueries cancels an in-flight refetch by
 * default, each one also aborts the read the previous message started.
 *
 * The window is fixed, not a debounce: the first key of a window schedules the flush and later
 * keys never push it back. A debounce restarted by every message would postpone every update to
 * the end of an eleven-second rollout, which is the opposite of what an operator watching one
 * needs. A leading edge would let the first message of every cluster escape the batch. So the
 * added latency is at most one window, and only for data already on screen.
 *
 * Keys are deduplicated by TanStack's own hashKey, so "the same key" means here exactly what it
 * means in the cache — JSON.stringify would tell apart two equal params objects whose properties
 * happen to be in a different order.
 *
 * On flush, a queued key that an ancestor queued in the same window already covers is dropped.
 * That is not an optimization: invalidating ['services', 'detail', 'x'] and then ['services'] would
 * make the parent cancel and restart the refetch the child had just begun.
 *
 * Only invalidations go through here. Log streaming, heartbeats, status probes and toasts are
 * immediate and ordered, and must stay that way.
 */
export function createInvalidationQueue(
  client: InvalidationTarget,
  { windowMs }: InvalidationQueueOptions,
): InvalidationQueue {
  const pending = new Map<string, QueryKey>()
  let timer: ReturnType<typeof setTimeout> | null = null

  function clearTimer(): void {
    if (timer !== null) {
      clearTimeout(timer)
      timer = null
    }
  }

  function add(key: QueryKey): void {
    pending.set(hashKey(key), key)
    if (timer === null) timer = setTimeout(flush, windowMs)
  }

  function flush(): void {
    clearTimer()
    if (pending.size === 0) return

    const keys = outermost([...pending.entries()])
    pending.clear()

    for (const key of keys) void client.invalidateQueries({ queryKey: key })
  }

  function cancel(): void {
    clearTimer()
    pending.clear()
  }

  return { add, flush, cancel }
}

// outermost keeps only the keys no other queued key already covers, using the cache's own matching
// rule (partialMatchKey), so a key is dropped exactly when invalidating its ancestor would have
// reached it anyway. Shortest first, then by hash, so the result and its order are deterministic
// whatever order the messages arrived in.
function outermost(entries: [string, QueryKey][]): QueryKey[] {
  const ordered = entries.sort(([hashA, keyA], [hashB, keyB]) =>
    keyA.length - keyB.length || (hashA < hashB ? -1 : hashA > hashB ? 1 : 0),
  )

  const kept: QueryKey[] = []
  for (const [, key] of ordered) {
    if (!kept.some((ancestor) => partialMatchKey(key, ancestor))) kept.push(key)
  }

  return kept
}
