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


import { RefreshCw } from '@lucide/vue'
import type { Image } from '@/api/images'
import type { Translate } from '@/lib/translate'
import type { CommandCandidate } from './useCommandRegistry'

// The palette's image maintenance: a refresh for each service an available update applies to, and
// the full re-check of every image. Both are the admin's, like the routes behind them.

function refreshOpportunityCandidate(serviceId: string, name: string, img: Image, offlineReason: string | undefined, t: Translate): CommandCandidate {
  const base = {
    id: `refresh-opportunity-${serviceId}-${img.imageRef}`,
    group: 'maintenance' as const,
    label: t('shell.commandPalette.maintenanceJob.refreshOpportunity', { name }),
    hint: img.imageRef,
    icon: RefreshCw,
  }
  return offlineReason
    ? { ...base, blockedReason: offlineReason }
    : { ...base, danger: true, route: `/workloads/${serviceId}?confirm=refresh-digest` }
}

// One candidate per (eligible image, service using it) — a service can appear more than
// once if it shares an update-available image tag with another service.
export function refreshOpportunityCandidates(
  images: Image[],
  serviceNames: Map<string, string>,
  offlineReason: string | undefined,
  t: Translate,
): CommandCandidate[] {
  return images
    .filter((img) => img.updateState === 'update-available')
    .flatMap((img) => img.usedByServices.map((serviceId) => ({ serviceId, name: serviceNames.get(serviceId), img })))
    .filter((entry): entry is { serviceId: string; name: string; img: Image } => !!entry.name)
    .map((entry) => refreshOpportunityCandidate(entry.serviceId, entry.name, entry.img, offlineReason, t))
}

/**
 * Re-check every image for updates (Q-3): the same sweep the scheduled check runs. It opens the
 * Images tab's confirmation rather than running from the palette (Palette Safety), and needs no
 * agent, since the controller asks the registries itself.
 */
export function checkAllImagesCandidate(t: Translate): CommandCandidate {
  return {
    id: 'images-check-all',
    group: 'actions',
    label: t('shell.commandPalette.maintenanceJob.checkAllImages'),
    keywords: ['check', 'updates', 'registry', 'digests'],
    icon: RefreshCw,
    route: '/resources/images?confirm=check-all',
  }
}
