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

import { vi } from 'vitest'

type LocaleMethod = 'toLocaleString' | 'toLocaleDateString' | 'toLocaleTimeString'
type LocaleCall = (this: Date, locales?: Intl.LocalesArgument, options?: Intl.DateTimeFormatOptions) => string

/**
 * Makes the test's "browser" speak another locale: a Date's toLocale*String called with no locale,
 * or an empty list, answers in `locale`, as a browser set to it would. A date the console formats
 * through the UI locale must not change under it. Undone by vi.restoreAllMocks.
 */
export function useBrowserLocale(locale: string): void {
  const methods: LocaleMethod[] = ['toLocaleString', 'toLocaleDateString', 'toLocaleTimeString']
  for (const method of methods) {
    const original = Date.prototype[method] as LocaleCall
    vi.spyOn(Date.prototype, method).mockImplementation(function (this: Date, locales?: Intl.LocalesArgument, options?: Intl.DateTimeFormatOptions) {
      const browserDefault = locales === undefined || (Array.isArray(locales) && locales.length === 0)
      return original.call(this, browserDefault ? locale : locales, options)
    } as LocaleCall)
  }
}

/** What the UI locale's named format makes of a date, built independently of the code under test. */
export function inUiLocale(value: string | Date, format: Intl.DateTimeFormatOptions): string {
  return new Intl.DateTimeFormat('en', format).format(new Date(value))
}
