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

import { ref, watch } from 'vue'

/** Which way the Logs tab runs its lines. Oldest first is the default, as a terminal reads. */
export type LogsOrder = 'oldest' | 'newest'

// Remembered for the session, per the spec: the panel is mounted fresh on every open, and the
// order the operator chose survives closing and reopening it.
const ORDER_KEY = 'runhold.runtimePanel.logsOrder'

function readOrder(): LogsOrder {
  try {
    // Anything but a value this version wrote reads as the default.
    return window.sessionStorage.getItem(ORDER_KEY) === 'newest' ? 'newest' : 'oldest'
  } catch {
    // Storage can be disabled; the order still works, it just forgets.
    return 'oldest'
  }
}

function writeOrder(value: LogsOrder) {
  try {
    window.sessionStorage.setItem(ORDER_KEY, value)
  } catch {
    // Same as above: forgetting is the whole cost.
  }
}

/** The Logs tab's sort order, read from the session on creation and written back on every change. */
export function useLogsOrder() {
  const order = ref<LogsOrder>(readOrder())
  watch(order, writeOrder)

  return order
}
