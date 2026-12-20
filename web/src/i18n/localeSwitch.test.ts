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
import italian from './locales/it'
import type { MessageSchema } from './schema'

interface Shown { description: string, action: { label: string, onClick: () => void } }

const mocks = vi.hoisted(() => ({
  error: vi.fn<(title: string, options: Shown) => string>(),
  dismiss: vi.fn(),
  reload: vi.fn(),
}))

vi.mock('vue-sonner', () => ({ toast: { error: mocks.error, dismiss: mocks.dismiss } }))

const realLocation = window.location

// Each call is a fresh page load: the modules start over, and the storages are left as they were.
async function loadPage(languages: string[] = ['en']) {
  vi.resetModules()
  vi.spyOn(navigator, 'languages', 'get').mockReturnValue(languages)
  const { CATALOGS, i18n } = await import('./index')
  const page = await import('./localeSwitch')
  const catalog = vi.spyOn(CATALOGS as Record<'it', () => Promise<{ default: MessageSchema }>>, 'it').mockImplementation(arrives)
  return { ...page, catalog, i18n, language: () => [i18n.global.locale.value, document.documentElement.lang] }
}

const arrives = () => Promise.resolve({ default: italian })
const never = () => new Promise<never>(() => {})
const fails = () => Promise.reject(new TypeError('Failed to fetch dynamically imported module'))
const stored = () => localStorage.getItem('runhold.locale')
const lastToast = () => mocks.error.mock.lastCall![1]

describe('choosing the language', () => {
  beforeEach(() => {
    localStorage.clear()
    sessionStorage.clear()
    mocks.error.mockReset().mockImplementation(() => `toast-${mocks.error.mock.calls.length}`)
    mocks.dismiss.mockReset()
    mocks.reload.mockReset()
    Object.defineProperty(window, 'location', { configurable: true, value: { reload: mocks.reload } })
    vi.useFakeTimers()
  })

  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
    Object.defineProperty(window, 'location', { configurable: true, value: realLocation })
  })

  describe('at startup', () => {
    it('opens in the stored language, whatever the browser asks for', async () => {
      localStorage.setItem('runhold.locale', 'it')
      const page = await loadPage(['en'])
      expect(await page.initLocale()).toBeNull()
      expect(page.language()).toEqual(['it', 'it'])
    })

    it('opens in the browser language, and does not store it', async () => {
      const page = await loadPage(['ja', 'it-CH'])
      expect(await page.initLocale()).toBeNull()
      expect(page.language()).toEqual(['it', 'it'])
      expect(stored()).toBeNull()
    })

    it('opens in English when the browser asks for none that ships, or the stored one is unknown', async () => {
      localStorage.setItem('runhold.locale', 'xx')
      const page = await loadPage(['ja'])
      expect(await page.initLocale()).toBeNull()
      expect(page.language()).toEqual(['en', 'en'])
    })

    it('opens in English when the catalog fails, keeps the choice, and offers it again', async () => {
      localStorage.setItem('runhold.locale', 'it')
      const page = await loadPage()
      page.catalog.mockImplementation(fails)

      const showFailure = await page.initLocale()
      expect(page.language()).toEqual(['en', 'en'])
      expect(stored()).toBe('it')
      expect(mocks.error).not.toHaveBeenCalled()

      showFailure!()
      expect(mocks.error.mock.lastCall![0]).toBe('Could not load Italiano')
      expect(lastToast().action.label).toBe('Retry')
    })

    it('waits 3 seconds for a catalog and no longer', async () => {
      localStorage.setItem('runhold.locale', 'it')
      const page = await loadPage()
      page.catalog.mockImplementation(never)
      const done = vi.fn()
      void page.initLocale().then(done)

      await vi.advanceTimersByTimeAsync(2999)
      expect(done).not.toHaveBeenCalled()
      await vi.advanceTimersByTimeAsync(1)
      expect(done).toHaveBeenCalledWith(expect.any(Function))
      expect(page.language()).toEqual(['en', 'en'])
    })

    it('opens without storage', async () => {
      vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new DOMException('', 'SecurityError') })
      const page = await loadPage(['it'])
      expect(await page.initLocale()).toBeNull()
      expect(page.language()).toEqual(['it', 'it'])
    })
  })

  describe('from Settings', () => {
    it('switches, and stores the choice', async () => {
      const page = await loadPage()
      await page.setLocale('it')
      expect(page.language()).toEqual(['it', 'it'])
      expect(stored()).toBe('it')
      await page.setLocale('en')
      expect(stored()).toBe('en')
    })

    it('switches when the choice cannot be stored', async () => {
      const page = await loadPage()
      vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new DOMException('', 'QuotaExceededError') })
      await page.setLocale('it')
      expect(page.language()).toEqual(['it', 'it'])
    })

    it('changes nothing when the catalog fails, and Retry tries in place', async () => {
      localStorage.setItem('runhold.locale', 'en')
      const page = await loadPage()
      await page.initLocale()
      page.catalog.mockImplementationOnce(fails)

      await page.setLocale('it')
      expect(page.language()).toEqual(['en', 'en'])
      expect(stored()).toBe('en')

      lastToast().action.onClick()
      await vi.advanceTimersByTimeAsync(0)
      expect(mocks.dismiss).toHaveBeenCalledWith('toast-1')
      expect(page.language()).toEqual(['it', 'it'])
      expect(stored()).toBe('it')
      expect(page.catalog).toHaveBeenCalledTimes(2)
    })

    it('offers a reload once trying again failed too, which opens in the language asked for', async () => {
      localStorage.setItem('runhold.locale', 'en')
      const page = await loadPage()
      page.catalog.mockImplementation(fails)
      await page.setLocale('it')
      await page.setLocale('it')
      expect(lastToast().action.label).toBe('Reload')
      expect(mocks.reload).not.toHaveBeenCalled()

      lastToast().action.onClick()
      expect(mocks.reload).toHaveBeenCalledTimes(1)
      expect(stored()).toBe('en')

      const next = await loadPage()
      expect(await next.initLocale()).toBeNull()
      expect(next.language()).toEqual(['it', 'it'])
      expect(stored()).toBe('it')

      // Once only: the page after it goes by the stored choice.
      await next.setLocale('en')
      const after = await loadPage()
      await after.initLocale()
      expect(after.language()).toEqual(['en', 'en'])
    })

    it('keeps a catalog that arrives late without showing it, so the next try is immediate', async () => {
      const page = await loadPage()
      let arrive = () => {}
      page.catalog.mockImplementation(() => new Promise((resolve) => { arrive = () => void arrives().then(resolve) }))
      const switched = page.setLocale('it')
      await vi.advanceTimersByTimeAsync(3000)
      await switched
      expect(mocks.error).toHaveBeenCalledTimes(1)
      expect(page.catalogsPending()).toBe(true)

      arrive()
      await vi.advanceTimersByTimeAsync(0)
      expect(page.catalogsPending()).toBe(false)
      expect(page.i18n.global.locale.value).toBe('en')
      expect(stored()).toBeNull()

      lastToast().action.onClick()
      await vi.advanceTimersByTimeAsync(0)
      expect(page.language()).toEqual(['it', 'it'])
      expect(page.catalog).toHaveBeenCalledTimes(1)
    })

    it('waits again on a catalog still on its way, rather than asking for it twice', async () => {
      const page = await loadPage()
      page.catalog.mockImplementation(never)
      for (const label of ['Retry', 'Reload']) {
        const switched = page.setLocale('it')
        await vi.advanceTimersByTimeAsync(3000)
        await switched
        expect(lastToast().action.label).toBe(label)
      }
      expect(page.catalog).toHaveBeenCalledTimes(1)
    })

    it('lets the last choice win, whatever arrives after it', async () => {
      const page = await loadPage()
      let arrive = () => {}
      page.catalog.mockImplementation(() => new Promise((resolve) => { arrive = () => void arrives().then(resolve) }))
      const first = page.setLocale('it')
      await page.setLocale('en')
      arrive()
      await vi.advanceTimersByTimeAsync(0)
      await first
      expect(page.language()).toEqual(['en', 'en'])
      expect(stored()).toBe('en')
    })

    it('says nothing about a language no longer asked for', async () => {
      const page = await loadPage()
      page.catalog.mockImplementation(never)
      const first = page.setLocale('it')
      await page.setLocale('en')
      await vi.advanceTimersByTimeAsync(3000)
      await first
      expect(mocks.error).not.toHaveBeenCalled()
    })

    it('tells its own failures from any other', async () => {
      const page = await loadPage()
      const error = new TypeError('Failed to fetch dynamically imported module')
      page.catalog.mockImplementation(() => Promise.reject(error))
      await page.setLocale('it')
      expect(page.isCatalogError(error)).toBe(true)
      expect(page.isCatalogError(new TypeError('Failed to fetch dynamically imported module'))).toBe(false)
      expect(page.isCatalogError(undefined)).toBe(false)
    })
  })
})
