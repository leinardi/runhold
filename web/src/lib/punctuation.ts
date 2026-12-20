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

// What joins texts that code puts together, names into a list or sentences into a paragraph, in the
// UI's language. Intl.ListFormat writes a list that ends in "and" or "or"; these are for the ones
// that only go on. Text inside one message has its own marks. Label pairs, commands and other
// machine text keep theirs.

interface Punctuation {
  /** Between names: "castor, pollux". */
  names: string
  /** Between clauses that may hold commas of their own. */
  clauses: string
  /** Between sentences, and between a phrase and what completes it. */
  sentences: string
  /** Between the parts of one phrase that code puts together: "All nodes where env=prod". */
  phrases: string
  /** Around an aside, with the space before it. */
  aside: readonly [string, string]
}

const COMMON: Punctuation = { names: ', ', clauses: '; ', sentences: ' ', phrases: ' ', aside: [' (', ')'] }

// Full-width marks bring their own space.
const OWN: Readonly<Record<string, Punctuation>> = {
  'zh-CN': { names: '、', clauses: '；', sentences: '', phrases: '，', aside: ['（', '）'] },
}

function punctuation(): Punctuation {
  return OWN[i18n.global.locale.value] ?? COMMON
}

export function joinNames(names: readonly string[]): string {
  return names.join(punctuation().names)
}

export function joinClauses(clauses: readonly string[]): string {
  return clauses.join(punctuation().clauses)
}

/** Sentences as one paragraph; the ones that do not apply are left out. */
export function joinSentences(sentences: readonly (string | null | undefined)[]): string {
  return sentences.filter(Boolean).join(punctuation().sentences)
}

/** The parts of one phrase; the ones that do not apply are left out. */
export function joinPhrases(parts: readonly (string | null | undefined)[]): string {
  return parts.filter(Boolean).join(punctuation().phrases)
}

/**
 * A text and a trailer that brings its own separator ("· 9h ago"): a space between them in every
 * language, Chinese included, since the middle dot needs room on both sides.
 */
export function withTrailer(text: string | null | undefined, trailer: string | null | undefined): string {
  return [text, trailer].filter(Boolean).join(' ')
}

/** A text with an aside after it: "semver pinned (12)". */
export function withAside(text: string, aside: string | number): string {
  const [open, close] = punctuation().aside
  return `${text}${open}${aside}${close}`
}
