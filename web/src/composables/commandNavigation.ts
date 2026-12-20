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

import { CircleX, RefreshCw, TriangleAlert } from '@lucide/vue'
import { navItems, type NavItem } from '@/lib/navigation'
import type { Translate } from '@/lib/translate'
import type { CommandCandidate } from './useCommandRegistry'

function gotoCandidate(item: NavItem): CommandCandidate {
  return {
    id: `goto-${item.routeName}`,
    group: 'goto',
    label: item.gotoLabel,
    icon: item.icon,
    route: item.to,
  }
}

// The views an operator asks for by what is wrong rather than by where it lives ("show failed
// services"), each opening the list already narrowed to it. Their keywords are the words such a
// request is made of, so the palette's word matching finds the view whatever order they come in.
// Degraded has no workload filter of its own: a replica deficit is a problem row, so it is found
// through the problems view.
function viewCandidates(t: Translate): CommandCandidate[] {
  return [
    {
      id: 'view-workloads-attention',
      group: 'goto',
      label: t('shell.commandPalette.view.attention'),
      keywords: [t('shell.commandPalette.view.attentionKeywords')],
      icon: CircleX,
      route: '/workloads?filter=needsAttention',
    },
    {
      id: 'view-workloads-updates',
      group: 'goto',
      label: t('shell.commandPalette.view.updates'),
      keywords: [t('shell.commandPalette.view.updatesKeywords')],
      icon: RefreshCw,
      route: '/workloads?filter=updatesAvailable',
    },
    {
      id: 'view-problems',
      group: 'goto',
      label: t('shell.commandPalette.view.problems'),
      keywords: [t('shell.commandPalette.view.problemsKeywords')],
      icon: TriangleAlert,
      route: '/',
    },
  ]
}

/** The palette's Go to group: every navigation item, then the filtered views. */
export function navigationCandidates(t: Translate): CommandCandidate[] {
  return [...navItems(t).map(gotoCandidate), ...viewCandidates(t)]
}
