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

/** What the palette searches on a candidate. */
export interface Matchable {
  label: string
  hint?: string
  keywords?: string[]
}

// How well a candidate's label answers the whole query: the label itself, then a label that starts
// with it, then a candidate that only contains every word somewhere.
const RANK_EXACT = 0
const RANK_PREFIX = 1
const RANK_CONTAINS = 2

function words(query: string): string[] {
  return query.trim().toLowerCase().split(/\s+/).filter(Boolean)
}

function rankOf(label: string, phrase: string): number {
  const normalized = label.toLowerCase()
  if (normalized === phrase) return RANK_EXACT

  return normalized.startsWith(phrase) ? RANK_PREFIX : RANK_CONTAINS
}

/**
 * The candidates a palette query finds, best first, at most limit of them.
 *
 * The query is read as words, the way an operator types a command: "traefik logs", "logs traefik"
 * and "show failed services" all name what they want without knowing how its label is phrased. A
 * candidate matches when every word appears in its label, its hint or its keywords, in any order.
 * Exact and prefix label hits rank first; otherwise the candidates keep the order they came in.
 */
export function matchCommands<T extends Matchable>(candidates: readonly T[], query: string, limit: number): T[] {
  const tokens = words(query)
  if (tokens.length === 0) return candidates.slice(0, limit)

  const phrase = tokens.join(' ')

  return candidates
    .map((candidate, index) => ({
      candidate,
      index,
      haystack: [candidate.label, candidate.hint ?? '', ...(candidate.keywords ?? [])].join('\n').toLowerCase(),
    }))
    .filter(({ haystack }) => tokens.every((token) => haystack.includes(token)))
    .map((entry) => ({ ...entry, rank: rankOf(entry.candidate.label, phrase) }))
    .sort((left, right) => left.rank - right.rank || left.index - right.index)
    .slice(0, limit)
    .map(({ candidate }) => candidate)
}
