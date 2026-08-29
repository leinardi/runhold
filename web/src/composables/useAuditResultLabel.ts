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

import { useI18n } from 'vue-i18n'

/**
 * useAuditResultLabel returns a translator for audit results.
 *
 * Every surface that renders a result as a colour (a dot, a tinted icon) also needs it as text —
 * a state must never be carried by colour alone — and "indeterminate" in particular is unguessable
 * from a swatch: it means the mutation may or may not have taken effect.
 *
 * The switch spells out each key literally rather than interpolating one, so the i18n linter can
 * see every key that is actually used.
 */
export function useAuditResultLabel(): (result: string) => string {
  const { t } = useI18n()

  return (result: string): string => {
    switch (result) {
      case 'success':
        return t('activity.result.success')
      case 'failure':
        return t('activity.result.failure')
      case 'partial':
        return t('activity.result.partial')
      case 'indeterminate':
        return t('activity.result.indeterminate')
      default:
        return t('activity.result.unknown')
    }
  }
}
