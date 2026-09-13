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

import type { Ref } from 'vue'
import { useQueryClient, type QueryKey } from '@tanstack/vue-query'
import { errorMessage } from '@/api/client'
import { useToast } from '@/composables/useToast'

type ToastOptions = Parameters<ReturnType<typeof useToast>['success']>[1]

interface MutationFeedback {
  /** The request itself. */
  run: () => Promise<unknown>
  /** Held true while the request is out, when the surface shows a pending state. */
  pending?: Ref<boolean>
  /** Read after the request succeeds, so it names what the target is called by then. */
  success: () => string
  successOptions?: ToastOptions
  /** Caches refreshed after the success toast. Each is fired and not awaited. */
  invalidate?: () => QueryKey[]
  /** Runs last on success, inside the same error handling (a navigation away, say). */
  after?: () => Promise<unknown>
  /** The message used when the error carries none of its own; read only on failure. */
  errorFallback: () => string
}

// The one shape an inline action handler on a page or card takes: mark pending, send, report success
// and refresh what it changed, or report the error, and clear pending either way. The error is
// reported, never rethrown. Guards and dialog closing stay with the caller, before the call, because
// they differ per surface.
export function useMutateWithFeedback() {
  const toast = useToast()
  const queryClient = useQueryClient()

  return async function mutateWithFeedback(feedback: MutationFeedback): Promise<void> {
    if (feedback.pending) feedback.pending.value = true
    try {
      await feedback.run()
      if (feedback.successOptions) toast.success(feedback.success(), feedback.successOptions)
      else toast.success(feedback.success())
      for (const queryKey of feedback.invalidate?.() ?? []) {
        void queryClient.invalidateQueries({ queryKey })
      }
      await feedback.after?.()
    } catch (err) {
      toast.error(errorMessage(err, feedback.errorFallback()))
    } finally {
      if (feedback.pending) feedback.pending.value = false
    }
  }
}
