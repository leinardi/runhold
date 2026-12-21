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
import { i18n, SUPPORTED_LOCALES, type Locale } from '@/i18n'
import type { MessageSchema } from '@/i18n/schema'

// Every catalog at once, which the app never holds: apart from test/i18n.ts, so only the tests that
// read another language pay for them.
const catalogs = import.meta.glob<MessageSchema>('../i18n/locales/*/index.ts', { eager: true, import: 'default' })

for (const locale of SUPPORTED_LOCALES) {
  i18n.global.setLocaleMessage(locale, catalogs[`../i18n/locales/${locale}/index.ts`]!)
}

/** Runs fn with the app in a language, and puts the app back in English. */
export function inLocale<T>(locale: Locale, fn: () => T): T {
  i18n.global.locale.value = locale
  try {
    return fn()
  } finally {
    i18n.global.locale.value = 'en'
  }
}
