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

/**
 * Whether a digest refresh is available for a workload, and if not, why.
 *
 * One answer, shared by the card and the detail page. The two surfaces offer the same action
 * against the same target through the same endpoints, and a second copy of this reasoning would
 * eventually enable on one what the other disables — or, worse, dispatch a Compose workload to the
 * Swarm endpoint, which does not know its id.
 *
 * The ordering is the point. A viewer's role comes first: no reason after it is one a viewer can act
 * on. Then the server's own sentence wins over everything derived here, because the server is what
 * would refuse the request: `refreshBlockedReason` already covers mixed images, an offline agent, a
 * policy pin, a node with no Compose CLI, a missing credential and a workload kind that has no
 * refresh at all. Only when the server has no objection do the remaining client-side gates apply,
 * ordered by permanence: a kind does not change by waiting, a rollout in flight does.
 */

import type { Workload } from '@/api/workloads'
import { rolloutHold } from './workloadStatus'

/**
 * Which refresh operation a workload gets.
 *
 * `swarm` re-resolves a service's tag and rolls its tasks; `compose` runs the pinned Compose plugin
 * on the node that owns the project. A standalone container gets neither — nothing declares it, so
 * there is no declaration for a re-resolved digest to land in — and answers `null`.
 */
export type RefreshKind = 'swarm' | 'compose' | null

/**
 * Why a refresh is unavailable, as a code the caller translates.
 *
 * `server` is the exception: it means the reason is the server's own sentence, carried verbatim in
 * `serverReason` rather than restated here. Restating it would let Runhold's UI and its API give an
 * operator two different explanations of one refusal.
 */
export type RefreshBlockCode =
  | 'server'
  | 'adminOnly'
  | 'inFlight'
  | 'updatePaused'
  | 'rollbackPaused'
  | 'noCommand'
  | 'unsupportedType'

export interface RefreshGateInput {
  workload: Pick<Workload, 'type' | 'refreshBlockedReason' | 'refreshCommand'>
  isAdmin: boolean
  /**
   * Docker's Swarm rollout state, verbatim. A rollout or rollback in flight — moving or paused —
   * blocks a second, overlapping mutation; a paused one is named apart, since waiting never clears it.
   */
  rolloutState: string | null | undefined
}

export interface RefreshGate {
  /** The operation this workload would get, and therefore the endpoint to dispatch to. */
  kind: RefreshKind
  blocked: boolean
  code: RefreshBlockCode | null
  /** The server's own explanation, present only when `code` is `server`. */
  serverReason: string | null
}

/** refreshGate decides whether this workload's digest refresh may be offered. */
export function refreshGate(input: RefreshGateInput): RefreshGate {
  const { workload } = input
  const kind = refreshKind(workload.type)

  const blocked = (code: RefreshBlockCode, serverReason: string | null = null): RefreshGate => ({
    kind,
    blocked: true,
    code,
    serverReason,
  })

  // Both refresh endpoints sit in the admin router, so without this a viewer sees an enabled button
  // that answers 403 on click. Checked before the server's sentence too (QA-89): a viewer can act on
  // none of its reasons, and a pin's would describe an override only an admin can make.
  if (!input.isAdmin) return blocked('adminOnly')

  if (workload.refreshBlockedReason) return blocked('server', workload.refreshBlockedReason)

  // Checked before the rollout, because it is about the workload rather than about this moment: a
  // kind with no refresh operation never gains one.
  if (kind === null) return blocked('unsupportedType')

  switch (rolloutHold(input.rolloutState)) {
    case 'moving':
      return blocked('inFlight')
    case 'updatePaused':
      return blocked('updatePaused')
    case 'rollbackPaused':
      return blocked('rollbackPaused')
    default:
      break
  }

  // A Compose refresh is authorized by showing the exact command it will run, so a node that has
  // not reported one leaves nothing to authorize. The endpoint would still accept it; the
  // confirmation is what cannot be honest, which is why this is a client-side gate.
  if (kind === 'compose' && !workload.refreshCommand?.length) return blocked('noCommand')

  return { kind, blocked: false, code: null, serverReason: null }
}

function refreshKind(type: Workload['type']): RefreshKind {
  if (type === 'swarm') return 'swarm'
  if (type === 'compose') return 'compose'

  return null
}
