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
// The unit labels sizes are printed with, which a language that writes them differently replaces.
// Requests, exports and stored values never use them. Short durations are messages
// (common.duration), since their order and spacing are the language's too.

interface UnitLabels {
  /** Powers of 1000, as disks and images are sized. */
  decimal: readonly string[]
  /** Powers of 1024, as Docker reports memory. */
  binary: readonly string[]
}

const COMMON: UnitLabels = {
  decimal: ['B', 'KB', 'MB', 'GB', 'TB', 'PB', 'EB'],
  binary: ['B', 'KiB', 'MiB', 'GiB', 'TiB'],
}

const OWN: Readonly<Record<string, UnitLabels>> = {
  // French counts in octets.
  fr: { decimal: ['o', 'Ko', 'Mo', 'Go', 'To', 'Po', 'Eo'], binary: ['o', 'Kio', 'Mio', 'Gio', 'Tio'] },
  ru: { decimal: ['Б', 'КБ', 'МБ', 'ГБ', 'ТБ', 'ПБ', 'ЭБ'], binary: ['Б', 'КиБ', 'МиБ', 'ГиБ', 'ТиБ'] },
  uk: { decimal: ['Б', 'КБ', 'МБ', 'ГБ', 'ТБ', 'ПБ', 'ЕБ'], binary: ['Б', 'КіБ', 'МіБ', 'ГіБ', 'ТіБ'] },
}

export function unitLabels(locale: string): UnitLabels {
  return OWN[locale] ?? COMMON
}
