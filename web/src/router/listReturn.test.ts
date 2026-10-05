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

import { afterEach, describe, expect, it, vi } from 'vitest'
import type { App } from 'vue'
import type { Router } from 'vue-router'
import { useQueryParam } from '@/composables/useQueryParam'
import { rememberListReturns, returnToList } from '@/router/listReturn'
import { address, bootWebRouter, deferred, mountList, shutDown, ticks } from '@/test/webRouter'

let router: Router
let app: App

async function boot(url?: string) {
  const booted = await bootWebRouter(url)
  router = booted.router
  app = booted.app
  rememberListReturns(router)
}

function workloadsList() {
  return {
    search: useQueryParam('q', '', { idleMs: 400 }),
    type: useQueryParam('type', ''),
  }
}

// The navigation a Back starts: jsdom delivers popstate on a timer task, and the router settles it
// some promise turns later. Taken before the Back, so the landing cannot be missed.
let landed: Promise<void> = Promise.resolve()

function expectLanding() {
  landed = new Promise((resolve) => {
    const off = router.afterEach(() => {
      off()
      resolve()
    })
  })
}

async function popped() {
  await landed
  await ticks()
}

afterEach(() => {
  shutDown(router, app)
})

describe('returnToList', () => {
  it('goes back when the entry behind the detail page is the list', async () => {
    await boot('/workloads')
    const list = mountList(app, workloadsList)
    list.state.type.value = 'swarm'
    await ticks()
    await router.push('/workloads/w1')
    list.leave()

    const back = vi.spyOn(router, 'back')
    const push = vi.spyOn(router, 'push')
    expectLanding()
    await returnToList(router, 'workloads', '/workloads')
    await popped()

    expect(back).toHaveBeenCalledOnce()
    expect(push).not.toHaveBeenCalled()
    expect(router.currentRoute.value.fullPath).toBe('/workloads?type=swarm')
    expect(mountList(app, workloadsList).state.type.value).toBe('swarm')
  })

  it('still goes back to the filtered list after the detail page was reloaded', async () => {
    await boot('/workloads')
    const list = mountList(app, workloadsList)
    list.state.type.value = 'compose'
    await ticks()
    await router.push('/workloads/w1')
    list.leave()

    // A reload: a new router over the same browser session, which kept the history state.
    shutDown(router, app)
    await boot()
    expect(router.currentRoute.value.fullPath).toBe('/workloads/w1')

    expectLanding()
    await returnToList(router, 'workloads', '/workloads')
    await popped()

    expect(router.currentRoute.value.fullPath).toBe('/workloads?type=compose')
  })

  it('pushes the URL the list was left at when the entry behind is not the list', async () => {
    await boot('/workloads')
    const list = mountList(app, workloadsList)
    list.state.type.value = 'swarm'
    await ticks()
    await router.push('/nodes')
    list.leave()
    await router.push('/workloads/w1')

    const back = vi.spyOn(router, 'back')
    await returnToList(router, 'workloads', '/workloads')

    expect(back).not.toHaveBeenCalled()
    expect(router.currentRoute.value.fullPath).toBe('/workloads?type=swarm')
    expect(address()).toBe('/workloads?type=swarm')
  })

  it('falls back to the bare list when nothing is known of it', async () => {
    await boot('/nodes')
    await router.push('/workloads/w1')

    await returnToList(router, 'workloads', '/workloads')

    expect(router.currentRoute.value.fullPath).toBe('/workloads')
  })

  it('returns to a search typed just before opening a card', async () => {
    await boot('/workloads')
    const list = mountList(app, workloadsList)
    await ticks()

    const gate = deferred<boolean | undefined>()
    router.beforeEach((to) => (to.name === 'workload-detail' ? gate.promise : undefined))

    list.state.search.value = 'redis'
    const navigation = router.push('/workloads/w1')
    await ticks()
    gate.resolve(undefined)
    await navigation
    list.leave()
    expect(router.currentRoute.value.name).toBe('workload-detail')

    expectLanding()
    await returnToList(router, 'workloads', '/workloads')
    await popped()

    expect(router.currentRoute.value.fullPath).toBe('/workloads?q=redis')
    expect(mountList(app, workloadsList).state.search.value).toBe('redis')
  })
})
