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

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { defineComponent, h } from 'vue'
import { useQuery, type QueryKey } from '@tanstack/vue-query'
import { flushPromises } from '@vue/test-utils'
import { makeQueryClient, mountWithQuery } from '@/test/mountQuery'
import { createInvalidationQueue } from './queryInvalidationQueue'

const WINDOW_MS = 250

function stubClient() {
  const invalidateQueries = vi.fn()
  const keys = () => invalidateQueries.mock.calls.map(([filters]) => (filters as { queryKey: QueryKey }).queryKey)

  return { client: { invalidateQueries }, invalidateQueries, keys }
}

beforeEach(() => {
  vi.useFakeTimers()
})

afterEach(() => {
  vi.useRealTimers()
})

describe('createInvalidationQueue', () => {
  it('invalidates nothing until the window closes', () => {
    const { client, invalidateQueries } = stubClient()
    const queue = createInvalidationQueue(client, { windowMs: WINDOW_MS })

    queue.add(['audit'])
    vi.advanceTimersByTime(WINDOW_MS - 1)
    expect(invalidateQueries).not.toHaveBeenCalled()

    vi.advanceTimersByTime(1)
    expect(invalidateQueries).toHaveBeenCalledOnce()
  })

  it('dedupes a key queued many times in one window', () => {
    const { client, keys } = stubClient()
    const queue = createInvalidationQueue(client, { windowMs: WINDOW_MS })

    for (let idx = 0; idx < 21; idx++) queue.add(['audit'])
    vi.advanceTimersByTime(WINDOW_MS)

    expect(keys()).toEqual([['audit']])
  })

  // TanStack hashes object keys sorted, and so does the queue: two equal params objects are one
  // key however their properties were ordered. JSON.stringify would have seen two.
  it('dedupes by the cache\'s own hash, not by string form', () => {
    const { client, keys } = stubClient()
    const queue = createInvalidationQueue(client, { windowMs: WINDOW_MS })

    queue.add(['services', 'list', { stack: 'web', limit: 50 }])
    queue.add(['services', 'list', { limit: 50, stack: 'web' }])
    vi.advanceTimersByTime(WINDOW_MS)

    expect(keys()).toHaveLength(1)
  })

  it('drops a key its queued ancestor already covers, whichever arrived first', () => {
    const { client, keys } = stubClient()
    const queue = createInvalidationQueue(client, { windowMs: WINDOW_MS })

    queue.add(['services', 'detail', 'svc-1'])
    queue.add(['services'])
    queue.add(['services', 'timeline'])
    queue.add(['audit'])
    vi.advanceTimersByTime(WINDOW_MS)

    expect(keys()).toEqual([['audit'], ['services']])
  })

  // A sibling is not an ancestor: the timeline root does not cover a service's detail.
  it('keeps keys that only share a prefix with each other', () => {
    const { client, keys } = stubClient()
    const queue = createInvalidationQueue(client, { windowMs: WINDOW_MS })

    queue.add(['services', 'timeline'])
    queue.add(['services', 'detail', 'svc-1'])
    vi.advanceTimersByTime(WINDOW_MS)

    expect(keys()).toEqual([['services', 'timeline'], ['services', 'detail', 'svc-1']])
  })

  it('flushes in the same order whatever order the keys arrived in', () => {
    const first = stubClient()
    const second = stubClient()
    const queueA = createInvalidationQueue(first.client, { windowMs: WINDOW_MS })
    const queueB = createInvalidationQueue(second.client, { windowMs: WINDOW_MS })

    const incoming: QueryKey[] = [['nodes'], ['audit'], ['containers', 'detail', 'c'], ['workloads']]
    for (const key of incoming) queueA.add(key)
    for (const key of [...incoming].reverse()) queueB.add(key)
    vi.advanceTimersByTime(WINDOW_MS)

    expect(first.keys()).toEqual(second.keys())
  })

  // A window, not a debounce: later keys never push the flush back, so a long burst updates the
  // page every window instead of only at its end.
  it('is not postponed by keys arriving later in the window', () => {
    const { client, invalidateQueries } = stubClient()
    const queue = createInvalidationQueue(client, { windowMs: WINDOW_MS })

    queue.add(['audit'])
    vi.advanceTimersByTime(WINDOW_MS - 10)
    queue.add(['nodes'])
    vi.advanceTimersByTime(10)

    expect(invalidateQueries).toHaveBeenCalledTimes(2)
  })

  it('opens a new window for keys that arrive after a flush', () => {
    const { client, keys } = stubClient()
    const queue = createInvalidationQueue(client, { windowMs: WINDOW_MS })

    queue.add(['audit'])
    vi.advanceTimersByTime(WINDOW_MS)
    queue.add(['audit'])
    vi.advanceTimersByTime(WINDOW_MS)

    expect(keys()).toEqual([['audit'], ['audit']])
  })

  it('flush() invalidates synchronously and closes the window', () => {
    const { client, invalidateQueries } = stubClient()
    const queue = createInvalidationQueue(client, { windowMs: WINDOW_MS })

    queue.add(['audit'])
    queue.flush()
    expect(invalidateQueries).toHaveBeenCalledOnce()

    vi.advanceTimersByTime(WINDOW_MS)
    expect(invalidateQueries).toHaveBeenCalledOnce()
  })

  it('flush() with nothing queued invalidates nothing', () => {
    const { client, invalidateQueries } = stubClient()
    createInvalidationQueue(client, { windowMs: WINDOW_MS }).flush()
    expect(invalidateQueries).not.toHaveBeenCalled()
  })

  it('cancel() drops what is queued', () => {
    const { client, invalidateQueries } = stubClient()
    const queue = createInvalidationQueue(client, { windowMs: WINDOW_MS })

    queue.add(['audit'])
    queue.cancel()
    vi.advanceTimersByTime(WINDOW_MS)

    expect(invalidateQueries).not.toHaveBeenCalled()
  })
})

// invalidateQueries cancels an in-flight refetch by default. Invalidating a child and then its
// ancestor in the same pass would make the ancestor cancel and restart the refetch the child had
// just begun. A stub client never fetches, so only a real client with an active observer and a
// query slower than the window can show that.
describe('createInvalidationQueue against a real QueryClient', () => {
  it('lets a refetch slower than the window run to completion through a burst', async () => {
    const FETCH_MS = WINDOW_MS + 150
    const counts = { started: 0, completed: 0, aborted: 0 }
    const queryClient = makeQueryClient()

    mountWithQuery(defineComponent({
      setup() {
        useQuery({
          queryKey: ['services', 'detail', 'svc-1'],
          queryFn: ({ signal }) => new Promise((resolve, reject) => {
            counts.started++
            const timer = setTimeout(() => {
              counts.completed++
              resolve({ id: 'svc-1' })
            }, FETCH_MS)
            signal.addEventListener('abort', () => {
              clearTimeout(timer)
              counts.aborted++
              reject(new Error('aborted'))
            })
          }),
        })
        return () => h('div')
      },
    }), { queryClient })

    await vi.advanceTimersByTimeAsync(FETCH_MS)
    await flushPromises()
    expect(counts).toEqual({ started: 1, completed: 1, aborted: 0 })

    const queue = createInvalidationQueue(queryClient, { windowMs: WINDOW_MS })
    for (let idx = 0; idx < 21; idx++) {
      queue.add(['services', 'detail', 'svc-1'])
      queue.add(['services'])
      queue.add(['services', 'timeline', 'svc-1'])
    }

    await vi.advanceTimersByTimeAsync(WINDOW_MS)
    await vi.advanceTimersByTimeAsync(FETCH_MS)
    await flushPromises()

    expect(counts).toEqual({ started: 2, completed: 2, aborted: 0 })
  })
})
