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

/** The language numbers are written in: the console's, or the one a caller names. */
export function uiLocale(): string {
  return i18n.global.locale.value
}

/**
 * A number to so many decimals in the UI's language, "1.1" or "1,1", ungrouped. `toFixed` rounds it
 * and Intl only writes the result: Intl rounds halfway values its own way, and 1,150 bytes would
 * read 1.2 KB here against the 1.1 KB of the controller's own text.
 */
export function formatFixed(value: number, digits: number, locale: string = uiLocale()): string {
  return write(value, digits, digits, locale)
}

/** The same, without the decimals that are zero: "2", not "2.0". */
export function formatRounded(value: number, digits: number, locale: string = uiLocale()): string {
  return write(value, digits, 0, locale)
}

function write(value: number, digits: number, atLeast: number, locale: string): string {
  return new Intl.NumberFormat(locale, {
    minimumFractionDigits: atLeast, maximumFractionDigits: digits, useGrouping: false,
  }).format(Number(value.toFixed(digits)))
}

/** A percentage to one decimal, with the sign where the language puts it: "12.3%", "12,3 %". */
export function formatPercent(percent: number, locale: string = uiLocale()): string {
  return new Intl.NumberFormat(locale, {
    style: 'percent', minimumFractionDigits: 1, maximumFractionDigits: 1, useGrouping: false,
  }).format(Number(percent.toFixed(1)) / 100)
}
