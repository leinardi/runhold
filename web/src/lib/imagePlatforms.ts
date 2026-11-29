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


/** What an image reference's node entries differ by, and how many of it there are. */
export interface PlatformSpread {
  unit: 'platforms' | 'digests' | 'nodes'
  n: number
}

/**
 * Names what the multi-arch expansion lists by what differs between its entries: distinct
 * platforms first, then distinct digests, then nodes. One platform pulled at two digests on one node
 * is two entries and one platform, so it reads as two digests, never as two platforms (QA-182).
 */
export function platformSpread(nodes: readonly { nodeId: string, platform: string, digest?: string }[] | null | undefined): PlatformSpread {
  const entries = nodes ?? []
  const distinct = (pick: (entry: typeof entries[number]) => string) => new Set(entries.map(pick)).size
  const platforms = distinct((entry) => entry.platform)
  if (platforms > 1) return { unit: 'platforms', n: platforms }
  const digests = distinct((entry) => entry.digest ?? '')
  if (digests > 1) return { unit: 'digests', n: digests }
  return { unit: 'nodes', n: distinct((entry) => entry.nodeId) }
}
