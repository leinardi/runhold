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

// The vocabulary of the one alert dialog (docs/design_system/components/layout.md § Alert dialogs).
// A caller describes the action's consequence; the variant follows from that description and is
// never chosen by where the button sits.

export type ConfirmKind = 'primary' | 'danger'

export type ConfirmVariant = 'confirm' | 'review' | 'destroy' | 'preflight' | 'consequences'

/** Why the action cannot run, and what would let it. */
export interface ConfirmBlock {
  reason: string
  remedy?: string
}

/** The explicit, audited switch inside the preflight. */
export interface ConfirmOverride {
  label: string
  /** Defaults to the "admin only, recorded in the audit log" line. */
  detail?: string
}

/** One entry of a consequence list. A lead is set in bold before its text — markup without v-html. */
export interface ConfirmStep {
  lead?: string
  text: string
}

/** The running → resolved digest change, on the forensics .digline vocabulary. */
export interface PreflightDiffData {
  from: string
  to: string
  /** The resolved digest is the one already running: shown muted rather than as a change. */
  same?: boolean
  /** The image reference, which a digest refresh never changes. */
  reference?: string
  /** One more line under the diff, e.g. that the target is resolved only at execution. */
  note?: string
}

/** The blast-radius rows, in the contract's order. A row with no value is omitted, never invented. */
export interface PreflightRows {
  usedBy?: string
  protectedLabels?: string
  /** The update policy a forced run overrides: a policy, never a label. */
  policy?: string
  lastSeen?: string
  diff?: PreflightDiffData
  /** One sentence, or several facts each on its own line (a prune's plan, policy and limits). */
  willHappen?: string | string[]
}

export function confirmVariant(kind: ConfirmKind, hasPreflight: boolean, hasSteps: boolean): ConfirmVariant {
  if (kind === 'primary') return hasPreflight ? 'review' : 'confirm'
  if (hasSteps) return 'consequences'

  return hasPreflight ? 'preflight' : 'destroy'
}
