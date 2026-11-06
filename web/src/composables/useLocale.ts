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

import { i18n } from '@/i18n'

export type Locale = 'en' | 'it'

const STORAGE_KEY = 'runhold.locale'

function isLocale(value: string | null): value is Locale {
  return value === 'en' || value === 'it'
}

function apply(locale: Locale) {
  i18n.global.locale.value = locale
  document.documentElement.lang = locale
}

export function useLocale() {
  function setLocale(locale: Locale) {
    localStorage.setItem(STORAGE_KEY, locale)
    apply(locale)
  }

  function initLocale() {
    const stored = localStorage.getItem(STORAGE_KEY)
    apply(isLocale(stored) ? stored : 'en')
  }

  return { locale: i18n.global.locale, setLocale, initLocale }
}
