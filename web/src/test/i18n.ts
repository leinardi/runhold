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
import { datetimeFormats, i18n } from '@/i18n'
import en from '@/i18n/locales/en'
import { pluralRules } from '@/i18n/plurals'
import type { MessageSchema } from '@/i18n/schema'
import type { Translate } from '@/lib/translate'

/** The app's own translator, for the modules that are handed one. English unless inLocale says so. */
export const appT = i18n.global.t as unknown as Translate

export function makeTestI18n() {
  return createI18n<[MessageSchema], 'en'>({
    legacy: false,
    locale: 'en',
    fallbackLocale: 'en',
    messages: { en },
    datetimeFormats,
    pluralRules: pluralRules(['en']),
  })
}
