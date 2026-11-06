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

import { createI18n } from 'vue-i18n'
import { enMessages as en } from './locales/en'
import { itMessages as it } from './locales/it'
import type { MessageSchema } from './schema'

// Every date the console prints is formatted in the UI's locale through one of these, never in the
// browser's: an English console reading "16 ott 2026" is the drift theming-and-i18n.md rules out.
// The timezone stays the viewer's own; only the spelling follows the locale.
export const datetimeFormats = {
  en: {
    // A window's ends, as the Logs range names them: "Oct 16, 02:05 PM".
    short: { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' },
    // An absolute time to the second: "10/16/2026, 2:05:00 PM".
    dateTime: { year: 'numeric', month: 'numeric', day: 'numeric', hour: 'numeric', minute: '2-digit', second: '2-digit' },
    // A time of day in a list already grouped by date: "02:05 PM".
    time: { hour: '2-digit', minute: '2-digit' },
    // A hover's full answer, zone named: "Oct 16, 2026, 02:05:00 PM GMT+2".
    withZone: {
      year: 'numeric', month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', second: '2-digit', timeZoneName: 'short',
    },
  },
  it: {
    short: { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' },
    dateTime: { day: 'numeric', month: 'numeric', year: 'numeric', hour: '2-digit', minute: '2-digit', second: '2-digit' },
    time: { hour: '2-digit', minute: '2-digit' },
    withZone: {
      day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit', second: '2-digit', timeZoneName: 'short',
    },
  },
} as const

export const i18n = createI18n<[MessageSchema], 'en' | 'it', false>({
  legacy: false,
  locale: 'en',
  fallbackLocale: 'en',
  messages: { en, it },
  datetimeFormats,
  missingWarn: import.meta.env.DEV,
  fallbackWarn: import.meta.env.DEV,
})
