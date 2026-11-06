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

import { beforeEach, describe, expect, it, vi } from 'vitest'

describe('useLocale', () => {
  beforeEach(() => {
    vi.resetModules()
    const storage = new Map<string, string>()
    vi.stubGlobal('localStorage', {
      getItem: vi.fn((key: string) => storage.get(key) ?? null),
      setItem: vi.fn((key: string, value: string) => storage.set(key, value)),
    })
    document.documentElement.removeAttribute('lang')
  })

  it('restores Italian and applies it to the document', async () => {
    localStorage.setItem('runhold.locale', 'it')
    const { useLocale } = await import('./useLocale')

    const { initLocale, locale } = useLocale()
    initLocale()

    expect(locale.value).toBe('it')
    expect(document.documentElement.lang).toBe('it')
  })

  it('uses English for an invalid persisted locale', async () => {
    localStorage.setItem('runhold.locale', 'fr')
    const { useLocale } = await import('./useLocale')

    const { initLocale, locale } = useLocale()
    initLocale()

    expect(locale.value).toBe('en')
    expect(document.documentElement.lang).toBe('en')
  })

  it('persists a chosen locale and applies it', async () => {
    const { useLocale } = await import('./useLocale')

    const { setLocale, locale } = useLocale()
    setLocale('it')

    expect(localStorage.getItem('runhold.locale')).toBe('it')
    expect(locale.value).toBe('it')
    expect(document.documentElement.lang).toBe('it')
  })
})
