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

import { getCurrentScope, onScopeDispose } from 'vue'

// Three attempts, doubling. Long enough to ride out a redeploy or a laptop lid; short enough that
// a session that is really gone is reported rather than retried at forever.
const RETRY_DELAYS_MS = [1000, 2000, 4000]

/**
 * The automatic reconnect budget of a terminal session: one pending timer and the attempts spent.
 * The attempt count is only reset when the session is settled (cancelRetries) or the operator
 * explicitly resumes (resetAttempts), never between attempts, which would let the budget refill
 * itself and reconnect forever.
 */
export function useTerminalRetry() {
  let retryTimer: ReturnType<typeof setTimeout> | null = null
  let retryAttempt = 0

  /** Clears a pending retry without forgetting how many have been spent. */
  function clearRetryTimer() {
    if (retryTimer) clearTimeout(retryTimer)
    retryTimer = null
  }

  /** Clears the retry timer and the attempt count. */
  function cancelRetries() {
    clearRetryTimer()
    retryAttempt = 0
  }

  function resetAttempts() {
    retryAttempt = 0
  }

  function exhausted(): boolean {
    return retryAttempt >= RETRY_DELAYS_MS.length
  }

  /**
   * Spends the next attempt and schedules run after its delay. shouldRun is checked again when the
   * timer fires: the operator may have ended the session, unmounted, or started another one while
   * the retry was pending.
   */
  function schedule(shouldRun: () => boolean, run: () => void) {
    const delay = RETRY_DELAYS_MS[retryAttempt]

    retryAttempt += 1

    retryTimer = setTimeout(() => {
      if (!shouldRun()) return

      retryTimer = null
      run()
    }, delay)
  }

  if (getCurrentScope()) onScopeDispose(cancelRetries)

  return { clearRetryTimer, cancelRetries, resetAttempts, exhausted, schedule }
}
