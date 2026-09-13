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

import { useToast } from '@/composables/useToast'

// Copies an identifier to the clipboard and says so with a toast. With an error message the failure
// is reported the same way; without one it propagates to the caller, as a plain await would.
export function useCopyId() {
  const toast = useToast()

  return async function copyId(value: string, successMessage: string, errorMessage?: string): Promise<void> {
    if (errorMessage === undefined) {
      await navigator.clipboard.writeText(value)
      toast.success(successMessage)

      return
    }

    try {
      await navigator.clipboard.writeText(value)
      toast.success(successMessage)
    } catch {
      toast.error(errorMessage)
    }
  }
}
