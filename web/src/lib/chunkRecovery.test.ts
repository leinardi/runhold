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

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({
  toastError: vi.fn(),
  reload: vi.fn(),
  assign: vi.fn(),
}))

vi.mock('vue-sonner', () => ({ toast: { error: mocks.toastError, dismiss: vi.fn() } }))

const realLocation = window.location

// Each import is a fresh page load: the module's own state starts over, and sessionStorage, which
// is what survives a reload, is left as the last page wrote it.
async function loadPage() {
  vi.resetModules()

  return import('./chunkRecovery')
}

describe('recoverFromStaleChunk', () => {
  beforeEach(() => {
    window.sessionStorage.clear()
    mocks.toastError.mockReset()
    mocks.reload.mockReset()
    mocks.assign.mockReset()
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-10-23T12:00:00Z'))
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: {
        href: 'http://localhost/workloads?type=swarm',
        pathname: '/workloads',
        search: '?type=swarm',
        hash: '',
        reload: mocks.reload,
        assign: mocks.assign,
      },
    })
  })

  afterEach(() => {
    vi.useRealTimers()
    Object.defineProperty(window, 'location', { configurable: true, value: realLocation })
  })

  // A preload failure reloads; the reloaded page fails again, from the router and then from a
  // preload, and neither navigates: a chunk the build does not have can never loop the tab.
  it('navigates once across page loads, then asks for a reload', async () => {
    const first = await loadPage()
    expect(first.recoverFromStaleChunk(window.location.href)).toBe(true)
    expect(mocks.reload).toHaveBeenCalledTimes(1)
    expect(mocks.toastError).not.toHaveBeenCalled()

    vi.advanceTimersByTime(2_000)
    const second = await loadPage()
    expect(second.recoverFromStaleChunk('/containers')).toBe(false)

    vi.advanceTimersByTime(2_000)
    const third = await loadPage()
    expect(third.recoverFromStaleChunk(window.location.href)).toBe(false)

    expect(mocks.reload).toHaveBeenCalledTimes(1)
    expect(mocks.assign).not.toHaveBeenCalled()
    expect(mocks.toastError).toHaveBeenCalledTimes(2)
    expect(mocks.toastError).toHaveBeenLastCalledWith(
      'Runhold was updated — reload the page',
      expect.objectContaining({ id: 'stale-chunk' }),
    )
  })

  it('loads the route being navigated to when the router fails first', async () => {
    const page = await loadPage()

    expect(page.recoverFromStaleChunk('/containers/c1')).toBe(true)
    expect(mocks.assign).toHaveBeenCalledWith('/containers/c1')
    expect(mocks.reload).not.toHaveBeenCalled()
  })

  // Once the page has started navigating, a second failure on the dying page is neither a second
  // navigation nor a toast.
  it('does nothing more on the page that already navigated', async () => {
    const page = await loadPage()

    page.recoverFromStaleChunk(window.location.href)
    page.recoverFromStaleChunk('/containers')

    expect(mocks.reload).toHaveBeenCalledTimes(1)
    expect(mocks.assign).not.toHaveBeenCalled()
    expect(mocks.toastError).not.toHaveBeenCalled()
  })

  it('allows recovery again once the stamp is older than the window', async () => {
    const first = await loadPage()
    first.recoverFromStaleChunk(window.location.href)

    vi.advanceTimersByTime(29_999)
    expect((await loadPage()).recoverFromStaleChunk(window.location.href)).toBe(false)

    vi.advanceTimersByTime(1)
    expect((await loadPage()).recoverFromStaleChunk(window.location.href)).toBe(true)
    expect(mocks.reload).toHaveBeenCalledTimes(2)
  })

  // A clock that moved back leaves a stamp in the future; it does not hold recovery off.
  it('does not read a stamp from the future as a recent recovery', async () => {
    window.sessionStorage.setItem('runhold.staleChunkRecovery', String(Date.now() + 3_600_000))

    expect((await loadPage()).recoverFromStaleChunk(window.location.href)).toBe(true)
  })

  // Without the stamp a reload would not know it was the second attempt, so storage that refuses
  // the write is told rather than reloaded.
  it('asks for a reload when the stamp cannot be written', async () => {
    const setItem = vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new DOMException('quota', 'QuotaExceededError')
    })

    try {
      expect((await loadPage()).recoverFromStaleChunk(window.location.href)).toBe(false)
      expect(mocks.reload).not.toHaveBeenCalled()
      expect(mocks.toastError).toHaveBeenCalledTimes(1)
    } finally {
      setItem.mockRestore()
    }
  })
})

// The page a route chunk fails for is the route being navigated to: Vite reports the failed import
// as a preload error before the router sees it, while the URL still names the page being left.
describe('stale chunks during a navigation', () => {
  beforeEach(() => {
    window.sessionStorage.clear()
    mocks.toastError.mockReset()
    mocks.reload.mockReset()
    mocks.assign.mockReset()
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: {
        href: 'http://localhost/workloads',
        pathname: '/workloads',
        search: '',
        hash: '',
        reload: mocks.reload,
        assign: mocks.assign,
      },
    })
  })

  afterEach(() => {
    Object.defineProperty(window, 'location', { configurable: true, value: realLocation })
  })

  // Vite's preload helper: the failed import is reported as vite:preloadError first, and rethrown
  // to the importer only when no listener prevented the default.
  function staleChunk(page: Awaited<ReturnType<typeof loadPage>>) {
    return () => {
      const error = new TypeError('Failed to fetch dynamically imported module: /assets/Containers-old.js')
      const event = new Event('vite:preloadError', { cancelable: true })
      page.onPreloadError(event)

      return event.defaultPrevented ? Promise.resolve({ template: '<div />' }) : Promise.reject(error)
    }
  }

  async function routerFor(page: Awaited<ReturnType<typeof loadPage>>) {
    const { createRouter, createMemoryHistory } = await import('vue-router')
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/workloads', component: { template: '<div />' } },
        { path: '/containers/:id', component: staleChunk(page) },
      ],
    })
    page.watchNavigations(router)
    await router.push('/workloads')

    return router
  }

  it('loads the route being navigated to, not the page being left', async () => {
    const page = await loadPage()
    const router = await routerFor(page)

    await router.push('/containers/c1?tab=logs').catch(() => undefined)

    expect(mocks.assign).toHaveBeenCalledWith('/containers/c1?tab=logs')
    expect(mocks.reload).not.toHaveBeenCalled()
  })

  it('reloads the page when no navigation is pending', async () => {
    const page = await loadPage()
    await routerFor(page)

    const event = new Event('vite:preloadError', { cancelable: true })
    page.onPreloadError(event)

    expect(mocks.reload).toHaveBeenCalledTimes(1)
    expect(event.defaultPrevented).toBe(true)
  })

  // Inside the window the error is let through to the router, whose recovery is refused the same
  // way: one toast, no navigation.
  it('shows the toast and does not navigate when recovery was just made', async () => {
    window.sessionStorage.setItem('runhold.staleChunkRecovery', String(Date.now()))
    const page = await loadPage()
    const router = await routerFor(page)

    await router.push('/containers/c1').catch(() => undefined)

    expect(mocks.assign).not.toHaveBeenCalled()
    expect(mocks.reload).not.toHaveBeenCalled()
    expect(mocks.toastError).toHaveBeenCalled()
    expect(new Set(mocks.toastError.mock.calls.map((call) => (call[1] as { id: string }).id))).toEqual(new Set(['stale-chunk']))
  })
})

// Vite reports a catalog that failed to load as it does any chunk, before the language switch that
// asked for it hears of it. Losing a language costs nobody the page.
describe('a catalog on its way', () => {
  const failure = () => new TypeError('Failed to fetch dynamically imported module: /assets/it-old.js')

  function report(page: Awaited<ReturnType<typeof loadPage>>, payload: unknown): Event {
    const event = Object.assign(new Event('vite:preloadError', { cancelable: true }), { payload })
    page.onPreloadError(event)

    return event
  }

  // A page whose Italian catalog fails with error once fail is called.
  async function loadingItalian(error: unknown) {
    const page = await loadPage()
    const { CATALOGS } = await import('@/i18n')
    const { setLocale } = await import('@/i18n/localeSwitch')
    let fail = () => {}
    vi.spyOn(CATALOGS, 'it').mockImplementation(() => new Promise((_resolve, reject) => { fail = () => reject(error) }))
    const switched = setLocale('it')

    return { page, fail: () => { fail(); return switched } }
  }

  const aTask = () => new Promise(resolve => setTimeout(resolve))

  beforeEach(() => {
    window.sessionStorage.clear()
    for (const mock of Object.values(mocks)) mock.mockReset()
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: { href: 'http://localhost/workloads', pathname: '/workloads', search: '', hash: '', reload: mocks.reload, assign: mocks.assign },
    })
  })

  afterEach(() => {
    vi.restoreAllMocks()
    Object.defineProperty(window, 'location', { configurable: true, value: realLocation })
  })

  it('does not reload the page when it fails, and lets the switch hear of it', async () => {
    const error = failure()
    const { page, fail } = await loadingItalian(error)

    const event = report(page, error)
    await fail()
    await aTask()

    expect(event.defaultPrevented).toBe(false)
    expect(mocks.reload).not.toHaveBeenCalled()
  })

  it('still recovers from a page chunk that fails meanwhile', async () => {
    const error = failure()
    const { page, fail } = await loadingItalian(error)

    report(page, error)
    report(page, failure())
    await fail()
    await aTask()

    expect(mocks.reload).toHaveBeenCalledTimes(1)
  })
})

describe('isChunkLoadError', () => {
  it.each([
    'Failed to fetch dynamically imported module: http://localhost/assets/Page-abc.js',
    'Importing a module script failed.',
    'error loading dynamically imported module: http://localhost/assets/Page-abc.js',
    'Unable to preload CSS for /assets/Page-abc.css',
  ])('recognises %s', async (message) => {
    const { isChunkLoadError } = await loadPage()

    expect(isChunkLoadError(new TypeError(message))).toBe(true)
  })

  it('leaves any other error alone', async () => {
    const { isChunkLoadError } = await loadPage()

    expect(isChunkLoadError(new Error('Request failed with status 500'))).toBe(false)
  })
})
