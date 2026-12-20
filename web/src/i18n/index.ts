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
import en from './locales/en'
import { pluralRules } from './plurals'
import type { MessageSchema } from './schema'

/** The shipped languages, the one list everything else follows. Settings offers them in this order. */
export const SUPPORTED_LOCALES = ['en', 'cs', 'de', 'es', 'fr', 'it', 'nl', 'pl', 'pt-BR', 'ru', 'sv', 'uk', 'zh-CN'] as const
export type Locale = (typeof SUPPORTED_LOCALES)[number]

// English is in the bundle, as the source and the fallback. Every other catalog is its own chunk,
// downloaded when its language is chosen (localeSwitch.ts).
export const CATALOGS: Readonly<Record<Exclude<Locale, 'en'>, () => Promise<{ default: MessageSchema }>>> = {
  cs: () => import('./locales/cs'),
  de: () => import('./locales/de'),
  es: () => import('./locales/es'),
  fr: () => import('./locales/fr'),
  it: () => import('./locales/it'),
  nl: () => import('./locales/nl'),
  pl: () => import('./locales/pl'),
  'pt-BR': () => import('./locales/pt-BR'),
  ru: () => import('./locales/ru'),
  sv: () => import('./locales/sv'),
  uk: () => import('./locales/uk'),
  'zh-CN': () => import('./locales/zh-CN'),
}

const SIMPLIFIED_CHINESE = /^zh(?:-cn|-sg|-hans(?:-.+)?)?$/

/**
 * The shipped language a tag names, whatever its case: every Portuguese is the Brazilian one, and
 * Simplified Chinese is zh-CN, which Traditional Chinese is not.
 */
export function resolveLocale(tag: string, supported: readonly string[] = SUPPORTED_LOCALES): string | null {
  const lower = tag.toLowerCase()
  const named = /^pt(?:-|$)/.test(lower) ? 'pt-br' : SIMPLIFIED_CHINESE.test(lower) ? 'zh-cn' : lower
  return supported.find(locale => locale.toLowerCase() === named) ?? null
}

// A browser language: its own, else its base language's. A Chinese tag has no other to fall back on.
function browserLocale(tag: string, supported: readonly string[]): string | null {
  const base = tag.split('-')[0] ?? ''
  return resolveLocale(tag, supported) ?? (base.toLowerCase() === 'zh' ? null : resolveLocale(base, supported))
}

/** The first of the browser's languages that ships, or English. */
export function detectLocale(languages: readonly string[], supported: readonly string[] = SUPPORTED_LOCALES): string {
  for (const tag of languages) {
    const match = browserLocale(tag, supported)
    if (match !== null) return match
  }
  return 'en'
}

// Every date the console prints is formatted in the UI's language through one of these, never in
// the browser's: an English console reading "16 ott 2026" is the drift theming-and-i18n.md rules
// out. The timezone stays the viewer's own; only the spelling follows the language. The parts are
// the same everywhere, in the order each language writes them; the hour of an exact time is padded
// except where it is read on a 12-hour clock.
function dateFormatsOf(locale: string) {
  return {
    // A window's ends, as the Logs range names them: "Oct 16, 02:05 PM".
    short: { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' },
    // An absolute time to the second: "10/16/2026, 2:05:00 PM".
    dateTime: {
      year: 'numeric', month: 'numeric', day: 'numeric', hour: locale === 'en' ? 'numeric' : '2-digit', minute: '2-digit', second: '2-digit',
    },
    // A time of day in a list already grouped by date: "02:05 PM".
    time: { hour: '2-digit', minute: '2-digit' },
    // A hover's full answer, zone named: "Oct 16, 2026, 02:05:00 PM GMT+2".
    withZone: {
      year: 'numeric', month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', second: '2-digit', timeZoneName: 'short',
    },
  } as const
}

/** The named formats the console's dates are printed in (lib/dateFormat.ts). */
export type DateFormat = keyof ReturnType<typeof dateFormatsOf>

export const datetimeFormats = Object.fromEntries(
  SUPPORTED_LOCALES.map(locale => [locale, dateFormatsOf(locale)]),
) as Record<Locale, ReturnType<typeof dateFormatsOf>>

export const i18n = createI18n<[MessageSchema], Locale, false>({
  legacy: false,
  locale: 'en',
  fallbackLocale: 'en',
  // The others arrive through setLocaleMessage.
  messages: { en } as Record<Locale, MessageSchema>,
  datetimeFormats,
  pluralRules: pluralRules(SUPPORTED_LOCALES),
  missingWarn: import.meta.env.DEV,
  fallbackWarn: import.meta.env.DEV,
})
