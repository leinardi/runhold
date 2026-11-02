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

import { afterEach, describe, expect, it } from 'vitest'
import { defineComponent, effectScope, nextTick, ref } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import { routes } from './routes'
import { __resetDocumentTitle, buildTitle, installDocumentTitle, useDocumentTitle } from './documentTitle'

// The route table as routes.ts asks to be tested: a router of its own over it. The pages are
// swapped for an empty component, since what is under test is each route's title, not its page.
function makeRouter() {
  const blank = defineComponent({ template: '<div/>' })
  const router = createRouter({
    history: createMemoryHistory(),
    routes: routes.map((route) => ({ ...route, component: blank }) as typeof route),
  })
  installDocumentTitle(router)

  return router
}

afterEach(() => {
  __resetDocumentTitle()
})

// QA-113: a tab names its page, and on a detail page the object it shows.
describe('document title', () => {
  it('builds the two shapes', () => {
    expect(buildTitle('Workloads')).toBe('Workloads — Runhold')
    expect(buildTitle('Workloads', 'api')).toBe('api · Workloads — Runhold')
    expect(buildTitle(null)).toBe('Runhold')
  })

  it.each([
    ['/', 'Dashboard — Runhold'],
    ['/workloads', 'Workloads — Runhold'],
    ['/workloads/svc_1', 'Workloads — Runhold'],
    ['/containers', 'Containers — Runhold'],
    ['/nodes/n1', 'Nodes — Runhold'],
    ['/resources/volumes', 'Resources — Runhold'],
    ['/maintenance/nightly', 'Maintenance — Runhold'],
    ['/activity', 'Activity — Runhold'],
    ['/settings', 'Settings — Runhold'],
    ['/no/such/page', 'Page Not Found — Runhold'],
  ])('titles %s as %s', async (path, title) => {
    const router = makeRouter()
    await router.push(path)
    await nextTick()

    expect(document.title).toBe(title)
  })

  it('gives every route a title', () => {
    for (const route of routes) expect(route.meta?.titleKey, route.path).toBeTruthy()
  })

  it('adds a detail page\'s object name once it loads, and drops it when the page goes', async () => {
    const router = makeRouter()
    await router.push('/containers/c1')
    const name = ref<string | undefined>(undefined)
    // An effect scope stands in for the page: the name is released when the scope ends, as with a page.
    const page = effectScope()
    page.run(() => useDocumentTitle(() => name.value))
    await nextTick()
    expect(document.title).toBe('Containers — Runhold')

    name.value = 'web-1'
    await nextTick()
    expect(document.title).toBe('web-1 · Containers — Runhold')

    page.stop()
    await router.push('/containers')
    await nextTick()
    expect(document.title).toBe('Containers — Runhold')
  })

  it('keeps the next page\'s name when the previous page finishes leaving after it', async () => {
    const router = makeRouter()
    await router.push('/containers/c2')
    const leaving = effectScope()
    leaving.run(() => useDocumentTitle(() => 'web-1'))
    const arriving = effectScope()
    arriving.run(() => useDocumentTitle(() => 'web-2'))
    leaving.stop()
    await nextTick()

    expect(document.title).toBe('web-2 · Containers — Runhold')
    arriving.stop()
  })
})
