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

export type SortDir = 'asc' | 'desc' | null

export function nextSortDir(current: SortDir): SortDir {
  if (current === null) return 'asc'
  if (current === 'asc') return 'desc'
  return null
}

export function sortRows<T>(rows: T[], key: keyof T, dir: SortDir): T[] {
  if (!dir) return rows
  return [...rows].sort((a, b) => {
    const av = a[key]
    const bv = b[key]
    const cmp = String(av ?? '').localeCompare(String(bv ?? ''), undefined, { numeric: true, sensitivity: 'base' })
    return dir === 'asc' ? cmp : -cmp
  })
}

// "Used by" is a count, and sortRows compares stringified values — String([]) and
// String([{…}]) are both useless for ordering. Sort that one column on the array length instead,
// so the canonical numeric SortTh behaves as the prototype specifies.
export function sortResourceRows<T extends { usedBy: unknown[] }>(
  rows: T[],
  key: string | null,
  dir: SortDir,
): T[] {
  if (!key || !dir) return rows
  if (key === 'usedBy') {
    const factor = dir === 'asc' ? 1 : -1
    return [...rows].sort((a, b) => (a.usedBy.length - b.usedBy.length) * factor)
  }
  return sortRows(rows, key as keyof T, dir)
}
