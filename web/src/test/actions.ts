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

import { expect } from 'vitest'
import type { VueWrapper } from '@vue/test-utils'
import ActionBtn from '@/components/detail/ActionBtn.vue'

/** The action-bar button carrying this label, for assertions and for clicking it. */
export function actionButton(wrapper: VueWrapper, label: string) {
  return wrapper.findAllComponents(ActionBtn).find((c) => c.props('label') === label)!
}

export function expectActionDisabled(wrapper: VueWrapper, label: string, reason: string) {
  const btn = actionButton(wrapper, label)
  expect(btn.props('disabled')).toBe(true)
  expect(btn.props('reason')).toBe(reason)
}

export function expectActionEnabled(wrapper: VueWrapper, label: string) {
  expect(actionButton(wrapper, label).props('disabled')).toBe(false)
}

/** The reason a BlockedBtn gives for a refused control: the tooltip its aria-describedby names. */
export function reasonOf(wrapper: VueWrapper, control: { attributes: (name: string) => string | undefined }) {
  const id = control.attributes('aria-describedby')
  return id ? wrapper.find(`[id="${id}"]`).text() : undefined
}
