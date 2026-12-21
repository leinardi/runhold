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
import type { PruneResult } from '@/api/maintenance'
import { formatBytes, PRUNE_CATEGORIES } from '@/lib/pruneFormat'

// The controller's own words, not UI copy, so deliberately not translated.
const CATEGORY_LABEL: Record<(typeof PRUNE_CATEGORIES)[number], string> = {
  containers: 'containers',
  networks: 'networks',
  images: 'images',
  buildCache: 'build cache',
  volumes: 'volumes',
}

// Imitates the detail the controller writes on a prune target, for a fixture that gives the
// structured result without a sentence of its own.
export function controllerPruneDetail(result: PruneResult | undefined): string {
  const parts = PRUNE_CATEGORIES.filter(cat => result?.[cat]).map((cat) => {
    const entry = result![cat]!
    const part = `${CATEGORY_LABEL[cat]}: ${entry.count} (${formatBytes(entry.spaceReclaimed, 'en')})`
    return entry.protectedSkipped ? `${part}, ${entry.protectedSkipped} protected skipped` : part
  })
  return parts.length ? parts.join('; ') : 'nothing to prune'
}
