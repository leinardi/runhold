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

import { useRouter } from 'vue-router'
import { toast } from 'vue-sonner'

export function useToast() {
  const router = useRouter()

  // fallow-ignore-next-line complexity
  function success(message: string, opts?: { actionLabel?: string; actionTo?: string; description?: string }) {
    toast.success(message, {
      description: opts?.description,
      action:
        opts?.actionLabel && opts?.actionTo
          ? { label: opts.actionLabel, onClick: () => router.push(opts.actionTo!) }
          : undefined,
    })
  }

  // Same options as success: a failure an operator can act on (a registry check that could not
  // authenticate, say) is exactly where a link to the settings that fix it belongs.
  // fallow-ignore-next-line complexity
  function error(message: string, opts?: { actionLabel?: string; actionTo?: string; description?: string }) {
    toast.error(message, {
      description: opts?.description,
      action:
        opts?.actionLabel && opts?.actionTo
          ? { label: opts.actionLabel, onClick: () => router.push(opts.actionTo!) }
          : undefined,
    })
  }

  return { success, error }
}
