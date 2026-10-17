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

import { i18n, type datetimeFormats } from '@/i18n'

/** The named formats the console's dates are printed in (i18n/index.ts). */
export type DateFormat = keyof (typeof datetimeFormats)['en']

/**
 * A date in the UI's locale, in one of the named formats. An unparseable value reads "Invalid
 * Date", as the browser's own formatting did, rather than letting Intl throw mid-render.
 */
export function formatDateAs(value: string | number | Date, format: DateFormat): string {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return String(date)
  return i18n.global.d(date, format)
}
