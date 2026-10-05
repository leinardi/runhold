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

import { afterEach, describe, expect, it, vi, type MockInstance } from 'vitest'
import type { App } from 'vue'
import { isNavigationFailure, NavigationFailureType, type Router } from 'vue-router'
import { oneOf, useQueryParam } from '@/composables/useQueryParam'
import { useResourceFilters } from '@/composables/useResourceFilters'
import {
  address,
  bootWebRouter,
  deferred,
  mountList as mountListIn,
  shutDown,
  ticks,
} from '@/test/webRouter'

let router: Router
let app: App
let writes: MockInstance
let navigationReplace: MockInstance
// When each history write happened, by the (possibly fake) clock.
let writeTimes: number[] = []

async function boot(url: string) {
  const booted = await bootWebRouter(url)
  router = booted.router
  app = booted.app

  const history = router.options.history
  const replace = history.replace.bind(history)
  writeTimes = []
  writes = vi.spyOn(history, 'replace').mockImplementation((to, data) => {
    writeTimes.push(Date.now())
    replace(to, data)
  })
  navigationReplace = vi.spyOn(router, 'replace')
}

function mountList<T>(setup: () => T) {
  return mountListIn(app, setup)
}

const CHIP_ALIASES: Record<string, string> = { attention: 'needsAttention' }

function workloadsList() {
  return {
    search: useQueryParam('q', '', { idleMs: 400 }),
    chip: useQueryParam('filter', 'all', {
      parse: (raw) => (raw === 'all' || raw === 'needsAttention' ? raw : CHIP_ALIASES[raw]),
    }),
    type: useQueryParam('type', '', { parse: oneOf(['swarm', 'compose', 'standalone']) }),
    sort: useQueryParam('sort', 'attention', { parse: oneOf(['attention', 'name']) }),
  }
}

afterEach(() => {
  // Not one write in any test goes through a router navigation.
  expect(navigationReplace).not.toHaveBeenCalled()
  shutDown(router, app)
  vi.useRealTimers()
})

describe('list query registry: the URL is a function of state', () => {
  it('seeds, rejects, omits the fallback, keeps foreign keys and canonicalises on arrival', async () => {
    await boot('/workloads?filter=attention&sort=bogus&type=compose&foo=bar')
    const { state } = mountList(workloadsList)

    expect(state.chip.value).toBe('needsAttention')
    expect(state.sort.value).toBe('attention')
    expect(state.type.value).toBe('compose')

    await ticks()

    expect(address()).toBe('/workloads?filter=needsAttention&type=compose&foo=bar')
    expect(writes).toHaveBeenCalledOnce()

    state.type.value = ''
    await ticks()

    expect(address()).toBe('/workloads?filter=needsAttention&foo=bar')
  })

  it('writes changes made in the same tick once', async () => {
    await boot('/workloads')
    const { state } = mountList(workloadsList)
    await ticks()
    expect(writes).not.toHaveBeenCalled()

    state.type.value = 'swarm'
    state.sort.value = 'name'
    state.chip.value = 'needsAttention'
    await ticks()

    expect(writes).toHaveBeenCalledOnce()
    expect(address()).toBe('/workloads?filter=needsAttention&type=swarm&sort=name')
  })

  it('clears search, facets and the run scope in one write, keeping the order', async () => {
    vi.useFakeTimers()
    await boot('/activity?runId=r1&order=oldest')
    const { state } = mountList(() => {
      const order = useQueryParam('order', 'newest', { parse: oneOf(['newest', 'oldest']) })
      const runId = useQueryParam('runId', '')
      const filters = useResourceFilters({
        facets: { result: '' },
        trimSearch: true,
        extraActive: () => runId.value !== '',
        onClear: () => { runId.value = '' },
      })

      return { order, runId, ...filters }
    })

    state.searchQuery.value = 'bob'
    await vi.advanceTimersByTimeAsync(400)
    state.facets.result.value = 'failure'
    await ticks()
    expect(address()).toBe('/activity?order=oldest&runId=r1&q=bob&result=failure')
    writes.mockClear()

    state.clearFilters()
    await ticks()

    expect(writes).toHaveBeenCalledOnce()
    expect(address()).toBe('/activity?order=oldest')
    expect(state.hasFilters.value).toBe(false)
    expect(state.order.value).toBe('oldest')
  })
})

describe('list query registry: the history-write budget', () => {
  function maxInAnyWindow(times: number[]): number {
    return Math.max(0, ...times.map((start) => times.filter((t) => t >= start && t < start + 30_000).length))
  }

  it('stays under 40 writes in any 30 s while typing for five minutes, and lands the final state', async () => {
    vi.useFakeTimers()
    await boot('/workloads')
    const { state } = mountList(workloadsList)
    await ticks()

    let typed = ''
    for (let step = 0; step * 450 < 5 * 60_000; step++) {
      typed = step % 50 === 49 ? '' : `${typed}a`.slice(-20)
      state.search.value = typed
      if (step % 7 === 0) state.type.value = state.type.value === 'swarm' ? 'compose' : 'swarm'
      await vi.advanceTimersByTimeAsync(450)
    }

    expect(maxInAnyWindow(writeTimes)).toBeLessThanOrEqual(40)

    // The trailing write lands whatever was typed meanwhile.
    await vi.advanceTimersByTimeAsync(31_000)
    const expected = new URLSearchParams()
    if (typed) expected.set('q', typed)
    expected.set('type', state.type.value)
    expect(address()).toBe(`/workloads?${expected.toString()}`)
    expect(maxInAnyWindow(writeTimes)).toBeLessThanOrEqual(40)
  })

  // The workloads bar as the page builds it: Clear filters is useResourceFilters', the sort is not.
  function workloadsBar() {
    return {
      sort: useQueryParam('sort', 'attention', { parse: oneOf(['attention', 'name']) }),
      ...useResourceFilters({ facets: { type: '' }, trimSearch: true }),
    }
  }

  it('still clears and flushes before leaving once the ordinary budget is spent', async () => {
    vi.useFakeTimers()
    await boot('/workloads')
    const { state } = mountList(workloadsBar)
    await ticks()

    // Thirty edits spend the ordinary budget — setting a facet back to its default among them.
    for (let i = 0; i < 30; i++) {
      state.facets.type.value = ['compose', '', 'swarm'][i % 3] as string
      await ticks()
    }
    state.facets.type.value = 'standalone'
    await ticks()
    state.facets.type.value = ''
    await ticks()
    state.facets.type.value = 'standalone'
    await ticks()
    const spent = writes.mock.calls.length
    expect(spent).toBe(30)
    expect(address()).not.toContain('standalone')

    // Clear filters draws on the reserved part.
    state.clearFilters()
    await ticks()
    expect(writes.mock.calls.length).toBe(spent + 1)
    expect(address()).toBe('/workloads')

    // So does the flush before leaving: the typed search reaches the entry Back returns to.
    state.searchQuery.value = 'redis'
    await router.push('/workloads/w1')
    expect(router.options.history.state.back).toBe('/workloads?q=redis')
  })

  it('queues even reserved writes once all 40 are spent, never throwing', async () => {
    vi.useFakeTimers()
    await boot('/workloads')
    const { state } = mountList(workloadsBar)
    await ticks()

    // Each step changes the sort and clears the filters in one tick: a reserved write, 40 in all.
    for (let i = 0; i < 40; i++) {
      state.sort.value = i % 2 === 0 ? 'name' : 'attention'
      state.clearFilters()
      await ticks()
    }
    expect(writes).toHaveBeenCalledTimes(40)

    expect(() => {
      state.sort.value = 'name'
      state.clearFilters()
    }).not.toThrow()
    await ticks()
    expect(writes).toHaveBeenCalledTimes(40)

    await vi.advanceTimersByTimeAsync(30_000)
    expect(writes).toHaveBeenCalledTimes(41)
    expect(address()).toBe('/workloads?sort=name')
  })
})

describe('list query registry: navigation', () => {
  it('flushes a search typed just before opening a card into the entry Back returns to', async () => {
    vi.useFakeTimers()
    await boot('/workloads')
    const list = mountList(workloadsList)
    await ticks()

    const gate = deferred<boolean | undefined>()
    router.beforeEach((to) => (to.name === 'workload-detail' ? gate.promise : undefined))

    list.state.search.value = 'redis'
    const navigation = router.push('/workloads/w1')
    await ticks()
    expect(address()).toBe('/workloads?q=redis')

    // The idle timer would have fired by now; nothing may land while the navigation is in flight.
    await vi.advanceTimersByTimeAsync(1_000)
    const writesBeforeLanding = writes.mock.calls.length
    gate.resolve(undefined)
    await navigation
    expect(router.currentRoute.value.name).toBe('workload-detail')
    expect(address()).toBe('/workloads/w1')
    expect(writes.mock.calls.length).toBe(writesBeforeLanding)
    list.leave()

    router.back()
    await vi.advanceTimersByTimeAsync(1)
    await ticks()
    expect(router.currentRoute.value.fullPath).toBe('/workloads?q=redis')

    const { state } = mountList(workloadsList)
    expect(state.search.value).toBe('redis')
  })

  it('leaves the entry a same-path Back lands on untouched by a write still pending', async () => {
    vi.useFakeTimers()
    await boot('/activity?runId=a')
    const { state } = mountList(() => ({
      runId: useQueryParam('runId', ''),
      search: useQueryParam('q', '', { idleMs: 400 }),
    }))
    await ticks()

    await router.push('/activity?runId=b')
    expect(state.runId.value).toBe('b')

    const gate = deferred<boolean | undefined>()
    router.beforeEach((to) => (to.query.runId === 'a' ? gate.promise : undefined))

    state.search.value = 'typed'
    const before = writes.mock.calls.length
    router.back()
    await vi.advanceTimersByTimeAsync(1)
    expect(address()).toBe('/activity?runId=a')

    // The idle timer fires while the Back waits on its guard.
    await vi.advanceTimersByTimeAsync(1_000)
    expect(writes.mock.calls.length).toBe(before)
    expect(address()).toBe('/activity?runId=a')

    gate.resolve(undefined)
    await ticks()

    expect(router.currentRoute.value.fullPath).toBe('/activity?runId=a')
    expect(state.runId.value).toBe('a')
    expect(state.search.value).toBe('')
    expect(address()).toBe('/activity?runId=a')
    expect(writes.mock.calls.length).toBe(before)
  })

  it('writes nothing while a navigation is in flight, and writes the state once it is aborted', async () => {
    await boot('/workloads')
    const { state } = mountList(workloadsList)
    await ticks()

    const gate = deferred<boolean | undefined>()
    router.beforeEach((to) => (to.name === 'nodes' ? gate.promise : undefined))
    const navigation = router.push('/nodes')
    await ticks()

    state.type.value = 'swarm'
    await ticks()
    expect(writes).not.toHaveBeenCalled()
    expect(address()).toBe('/workloads')

    gate.resolve(false)
    const failure = await navigation
    expect(isNavigationFailure(failure, NavigationFailureType.aborted)).toBe(true)
    await ticks()

    expect(address()).toBe('/workloads?type=swarm')
  })

  it('stays suspended while a navigation that superseded another is still in flight', async () => {
    await boot('/workloads')
    const { state } = mountList(workloadsList)
    await ticks()

    const first = deferred<boolean | undefined>()
    const second = deferred<boolean | undefined>()
    router.beforeEach((to) => {
      if (to.name === 'nodes') return first.promise
      if (to.name === 'containers') return second.promise

      return undefined
    })
    const superseded = router.push('/nodes')
    await ticks()
    const latest = router.push('/containers')
    await ticks()

    first.resolve(undefined)
    expect(isNavigationFailure(await superseded, NavigationFailureType.cancelled)).toBe(true)
    state.type.value = 'swarm'
    await ticks()
    expect(writes).not.toHaveBeenCalled()

    second.resolve(false)
    await latest
    await ticks()
    expect(address()).toBe('/workloads?type=swarm')
  })

  it('writes nothing once the page is no longer on its own entry', async () => {
    vi.useFakeTimers()
    await boot('/workloads')
    const { state } = mountList(workloadsList)
    await ticks()

    // The navigation away has landed and the page is not unmounted yet: its timers still fire.
    await router.push('/nodes')
    state.search.value = 'late'
    await vi.advanceTimersByTimeAsync(1_000)
    state.type.value = 'swarm'
    await ticks()

    expect(writes).not.toHaveBeenCalled()
    expect(address()).toBe('/nodes')
  })

  it('resets a dirty search when a link names the same list on another path', async () => {
    vi.useFakeTimers()
    await boot('/resources/networks')
    const { state } = mountList(() => ({
      search: useQueryParam('q', '', { idleMs: 400 }),
      safe: useQueryParam('safe', ''),
    }))
    await ticks()

    state.search.value = 'redis'
    await vi.advanceTimersByTimeAsync(400)
    expect(address()).toBe('/resources/networks?q=redis')

    await router.push('/resources/images')
    await ticks()

    expect(state.search.value).toBe('')
    expect(address()).toBe('/resources/images')
  })
})

describe('list query registry: a link to the page already showing', () => {
  it('resets search, facets and sort when the link names the bare list', async () => {
    vi.useFakeTimers()
    await boot('/workloads')
    const { state } = mountList(workloadsList)
    await ticks()

    state.search.value = 'api'
    state.type.value = 'swarm'
    state.sort.value = 'name'
    await vi.advanceTimersByTimeAsync(400)
    expect(address()).toBe('/workloads?q=api&type=swarm&sort=name')

    // The router still believes the page is at /workloads, so it rejects the link as a duplicate.
    const failure = await router.push('/workloads')
    expect(isNavigationFailure(failure, NavigationFailureType.duplicated)).toBe(true)
    await ticks()

    expect(state.search.value).toBe('')
    expect(state.type.value).toBe('')
    expect(state.sort.value).toBe('attention')
    expect(address()).toBe('/workloads')
  })

  // The router still holds the arrival query, so after the filter was cleared a link to the bare
  // list is a real navigation rather than a duplicate. It must not add an entry identical to the
  // current one, which would make the next Back seem to do nothing.
  it('adds no history entry for a link naming the URL already showing', async () => {
    await boot('/workloads?type=swarm')
    const { state } = mountList(workloadsList)
    await ticks()

    state.type.value = ''
    state.search.value = 'pending'
    state.search.value = ''
    await ticks()
    expect(address()).toBe('/workloads')
    const entries = window.history.length
    const position = router.options.history.state.position

    const failure = await router.push('/workloads')
    await ticks()

    expect(failure).toBeUndefined()
    expect(window.history.length).toBe(entries)
    expect(router.options.history.state.position).toBe(position)
    expect(router.currentRoute.value.fullPath).toBe('/workloads')
    expect(address()).toBe('/workloads')
    expect(state.type.value).toBe('')
  })

  it('still adds an entry for a link that resets a list the router does not hold', async () => {
    await boot('/workloads?filter=needsAttention')
    const { state } = mountList(workloadsList)
    await ticks()

    state.type.value = 'swarm'
    await ticks()
    expect(address()).toBe('/workloads?filter=needsAttention&type=swarm')
    const position = router.options.history.state.position as number

    await router.push('/workloads')
    await ticks()

    // A new entry, so Back returns to the filtered view the link reset.
    expect(router.options.history.state.position).toBe(position + 1)
    expect(router.options.history.state.back).toBe('/workloads?filter=needsAttention&type=swarm')
    expect(state.type.value).toBe('')
    expect(state.chip.value).toBe('all')
  })

  it('re-scopes Activity to the run a toast names after the scope was cleared', async () => {
    await boot('/activity?runId=r1')
    const { state } = mountList(() => {
      const runId = useQueryParam('runId', '')
      const filters = useResourceFilters({
        facets: { result: '' },
        extraActive: () => runId.value !== '',
        onClear: () => { runId.value = '' },
      })

      return { runId, ...filters }
    })
    await ticks()

    state.clearFilters()
    await ticks()
    expect(address()).toBe('/activity')

    const failure = await router.push('/activity?runId=r1')
    expect(isNavigationFailure(failure, NavigationFailureType.duplicated)).toBe(true)
    await ticks()

    expect(state.runId.value).toBe('r1')
    expect(address()).toBe('/activity?runId=r1')
  })
})
