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

import { computed, toValue } from 'vue'
import type { ComputedRef, MaybeRefOrGetter } from 'vue'

/** One line of a JSON diff: added and removed lines carry their "+ " / "- " marker in text. */
type DiffLine = { kind: 'added' | 'removed' | 'context'; text: string }

/** A run of pretty-printed JSON text, classified for syntax colouring. */
interface JsonToken {
  text: string
  kind: 'plain' | 'key' | 'string' | 'number' | 'boolean' | 'null'
}

// A line-level LCS diff of the two documents pretty-printed, which is what an operator compares when
// an inspect payload changes under them.
// fallow-ignore-next-line complexity
function computeDiff(prev: unknown, next: unknown): DiffLine[] {
  const oldLines = JSON.stringify(prev, null, 2).split('\n')
  const newLines = JSON.stringify(next, null, 2).split('\n')
  const m = oldLines.length
  const n = newLines.length
  const lcs: number[][] = Array.from({ length: m + 1 }, () => new Array(n + 1).fill(0))
  for (let i = 1; i <= m; i++) {
    for (let j = 1; j <= n; j++) {
      lcs[i][j] = oldLines[i - 1] === newLines[j - 1]
        ? lcs[i - 1][j - 1] + 1
        : Math.max(lcs[i - 1][j], lcs[i][j - 1])
    }
  }
  const result: DiffLine[] = []
  let i = m; let j = n
  while (i > 0 || j > 0) {
    if (i > 0 && j > 0 && oldLines[i - 1] === newLines[j - 1]) {
      result.unshift({ kind: 'context', text: oldLines[i - 1] })
      i--; j--
    } else if (j > 0 && (i === 0 || lcs[i][j - 1] >= lcs[i - 1][j])) {
      result.unshift({ kind: 'added', text: `+ ${newLines[j - 1]}` })
      j--
    } else {
      result.unshift({ kind: 'removed', text: `- ${oldLines[i - 1]}` })
      i--
    }
  }
  return result
}

/**
 * The diff half of an inspect view, shared by RuntimeDrawer and its InspectTab: whether the current
 * document differs from the previous one, and the line diff between them when it does.
 */
export function useJsonInspect(
  previous: MaybeRefOrGetter<unknown>,
  current: MaybeRefOrGetter<unknown>,
): { hasDiff: ComputedRef<boolean>; diffLines: ComputedRef<DiffLine[]> } {
  const hasDiff = computed(() => {
    const prev = toValue(previous)
    const next = toValue(current)
    if (!prev || !next) return false
    return JSON.stringify(prev) !== JSON.stringify(next)
  })

  const diffLines = computed<DiffLine[]>(() => {
    const prev = toValue(previous)
    const next = toValue(current)
    if (!hasDiff.value || !prev || !next) return []
    return computeDiff(prev, next)
  })

  return { hasDiff, diffLines }
}

// fallow-ignore-next-line complexity
export function tokenizeJson(text: string): JsonToken[] {
  if (!text) return []
  const tokens: JsonToken[] = []
  const re = /("(?:\\u[a-fA-F0-9]{4}|\\[^u]|[^\\"])*"\s*:|"(?:\\u[a-fA-F0-9]{4}|\\[^u]|[^\\"])*"|\btrue\b|\bfalse\b|\bnull\b|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?)/g
  let last = 0
  for (const match of text.matchAll(re)) {
    const index = match.index ?? 0
    if (index > last) tokens.push({ text: text.slice(last, index), kind: 'plain' })
    const value = match[0]
    tokens.push({ text: value, kind: jsonTokenKind(value) })
    last = index + value.length
  }
  if (last < text.length) tokens.push({ text: text.slice(last), kind: 'plain' })
  return tokens
}

// fallow-ignore-next-line complexity
function jsonTokenKind(value: string): JsonToken['kind'] {
  if (value.startsWith('"')) return value.trimEnd().endsWith(':') ? 'key' : 'string'
  if (value === 'true' || value === 'false') return 'boolean'
  if (value === 'null') return 'null'
  return 'number'
}
