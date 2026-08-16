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

import { computed, ref } from 'vue'
import { apiFetch } from '@/api/client'
import type { components } from '@/api/types.gen'

type Me = components['schemas']['Me']

const user = ref<Me | null>(null)
const isSessionPending = ref(true)
const isAdmin = computed(() => user.value?.role === 'admin')

function initials(name: string): string {
  return name
    .split(/\s+/)
    .slice(0, 2)
    .map((part) => part[0] ?? '')
    .join('')
    .toLowerCase()
}

export function useSession() {
  async function loadSession(): Promise<void> {
    isSessionPending.value = true
    try {
      const me = await apiFetch<Me>('/api/me')
      user.value = me
    } catch {
      user.value = null
    } finally {
      isSessionPending.value = false
    }
  }

  const userInitials = () => (user.value ? initials(user.value.displayName) : '—')

  return { user, userInitials, isAdmin, isSessionPending, loadSession }
}
