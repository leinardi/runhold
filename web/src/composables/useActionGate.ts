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

import { computed, type ComputedRef } from 'vue'
import type { ActionDef, ActionReasonCode } from '@/actions/actionDefs'

interface ActionGate<TTarget, TCtx, TReason> {
  def: ActionDef<TTarget, TCtx>
  /** Why the shared def blocks this action for the current target and context, if it does. */
  reasonCode: ComputedRef<ActionReasonCode | undefined>
  /** True whenever the def reports a reason. Surface-specific blocks are the caller's to add. */
  blocked: ComputedRef<boolean>
  /** The caller's own wording for the block, when it passed reasonFor. */
  reason: ComputedRef<TReason | undefined>
}

// The gate half of an action button, sourced from the shared def catalog (actions/actionDefs.ts) so a
// page, a card and the command palette cannot disagree about when an action is blocked. The text
// stays with the caller: the same code reads differently on a card and a detail page, so each passes
// its own reasonFor, which may consult anything else the surface knows.
export function useActionGate<TTarget, TCtx>(
  defs: readonly ActionDef<TTarget, TCtx>[],
  target: () => TTarget,
  ctx: () => TCtx,
) {
  return function gate<TReason = string>(
    id: string,
    reasonFor?: (code: ActionReasonCode | undefined) => TReason,
  ): ActionGate<TTarget, TCtx, TReason> {
    const def = defs.find((candidate) => candidate.id === id)
    if (!def) throw new Error(`unknown action: ${id}`)

    const reasonCode = computed(() => def.blockedReason(target(), ctx()))

    return {
      def,
      reasonCode,
      blocked: computed(() => !!reasonCode.value),
      reason: computed(() => reasonFor?.(reasonCode.value)),
    }
  }
}
