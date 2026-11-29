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


import { inject, provide, type InjectionKey } from 'vue'

const DISMISS_ACTION_SHEET: InjectionKey<() => void> = Symbol('dismissActionSheet')

/** Lets what DetailActionBar renders in its compact sheet close the sheet. */
export function provideActionSheetDismiss(dismiss: () => void): void {
  provide(DISMISS_ACTION_SHEET, dismiss)
}

/**
 * Closes the action sheet the caller sits in, if it sits in one. Outside a compact action bar there
 * is no sheet, and it does nothing.
 */
export function useActionSheetDismiss(): () => void {
  return inject(DISMISS_ACTION_SHEET, () => {})
}
