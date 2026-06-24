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

// Deterministic slug → UUID-shaped hex ID (FNV-32 hash).
// The reverse map is populated on first slugToId call so idToSlug round-trips.

const toId = new Map<string, string>()
const toSlug = new Map<string, string>()

function fnv32(s: string): number {
  let h = 0x811c9dc5
  for (let i = 0; i < s.length; i++) {
    h ^= s.charCodeAt(i)
    h = Math.imul(h, 0x01000193)
  }
  return h >>> 0
}

function makeId(slug: string): string {
  const a = fnv32(slug).toString(16).padStart(8, '0')
  const b = fnv32(slug + '\x01').toString(16).padStart(8, '0')
  const c = fnv32(slug + '\x02').toString(16).padStart(8, '0')
  const d = fnv32(slug + '\x03').toString(16).padStart(8, '0')
  // 8-4-4-4-12 UUID format
  return `${a}-${b.slice(0, 4)}-4${b.slice(5, 8)}-8${c.slice(1, 4)}-${d}${a.slice(0, 4)}`
}

export function slugToId(slug: string): string {
  let id = toId.get(slug)
  if (!id) {
    id = makeId(slug)
    toId.set(slug, id)
    toSlug.set(id, slug)
  }
  return id
}
