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

import { ref } from 'vue'

export const isConnected = ref(false)
export const isReconnecting = ref(false)
export const retryAt = ref<number | null>(null)
export const retryAttempt = ref(0)

const BASE_DELAY_MS = 2000
const MAX_DELAY_MS = 16000

export function scheduleRetry(): number {
  retryAttempt.value += 1
  const delay = Math.min(BASE_DELAY_MS * 2 ** (retryAttempt.value - 1), MAX_DELAY_MS)
  retryAt.value = Date.now() + delay
  return delay
}

export function resetRetry() {
  retryAttempt.value = 0
  retryAt.value = null
}

export function useConnectionState() {
  return { isConnected, isReconnecting, retryAt, retryAttempt, scheduleRetry, resetRetry }
}
