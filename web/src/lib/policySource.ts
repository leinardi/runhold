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
import type { Translate } from '@/lib/translate'

/**
 * Where an image's update policy came from, as the Images table shows it and its search matches it.
 * A source this build does not know is shown as the controller names it.
 */
export function policySourceLabel(t: Translate, source: string | null | undefined): string {
  switch (source) {
    case 'label': return t('resources.images.policySource.label')
    case 'inferred': return t('resources.images.policySource.inferred')
    case 'config': return t('resources.images.policySource.config')
    case 'default': return t('resources.images.policySource.default')
    default: return source ?? '—'
  }
}

/** Whether the search box's text, lower-cased, matches the source as the table words it. */
export function matchesPolicySource(t: Translate, source: string | null | undefined, query: string): boolean {
  return !!source && policySourceLabel(t, source).toLowerCase().includes(query)
}
