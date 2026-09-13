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

/** The three views RuntimeDrawer opens on. */
export type RuntimeTab = 'logs' | 'terminal' | 'inspect'

// The open state and starting tab of a page's or card's own RuntimeDrawer. The drawer reads the tab
// only when it opens, so the two travel together: every Logs, Terminal and Inspect button sets the
// tab and opens the drawer in one step, and closing leaves the tab where it was.
export function useRuntimeDrawerTarget() {
  const showRuntime = ref(false)
  const runtimeTab = ref<RuntimeTab>('inspect')

  function openRuntime(tab: RuntimeTab) {
    runtimeTab.value = tab
    showRuntime.value = true
  }

  return { showRuntime, runtimeTab, openRuntime }
}
