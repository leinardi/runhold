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
// Plural forms by each language's own rules. A message holds as many forms as its language needs for
// whole numbers: one (Chinese), two (English, French) or three (Polish, Russian: one, few, many), in
// that order. A form may change grammar only, never what the message says: Russian takes the first
// one for 21 as well as for 1 (theming-and-i18n.md, Plurals).

/** How many plural forms a message has in a language. */
export function pluralForms(locale: string): number {
  const categories = new Intl.PluralRules(locale).resolvedOptions().pluralCategories
  return categories.includes('few') ? 3 : categories.includes('one') ? 2 : 1
}

/**
 * vue-i18n's plural rules: the form a count takes. The last form takes every category without one of
 * its own (the rest, the "many" of 1,000,000 in French) and every fraction.
 */
export function pluralRules(locales: readonly string[]): Record<string, (count: number, forms: number) => number> {
  return Object.fromEntries(locales.map((locale) => {
    const rules = new Intl.PluralRules(locale)
    const last = pluralForms(locale) - 1
    return [locale, (count: number, forms: number) => {
      const category = Number.isInteger(count) ? rules.select(count) : 'other'
      const form = category === 'one' ? 0 : category === 'few' ? 1 : last
      return Math.min(form, forms - 1)
    }]
  }))
}
