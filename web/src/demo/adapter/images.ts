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

import { DEMO_NOW } from '../time'
import type { DLImageEntry } from '../dataset'
import { DL } from '../dataset'
import { overlayRelease, type Image, type RefreshHistoryList } from './mappers'
import { refreshRunsOf } from './services'

// fallow-ignore-next-line complexity
function toImage(entry: DLImageEntry): Image {
  const updateMap: Record<string, Image['updateState']> = {
    available: 'update-available',
    current: 'current',
    major: 'major-available',
    pinned: 'pinned',
    monitor: 'monitor',
    'registry-auth': 'auth-failed',
  }
  const parts = entry.ref.split('/')
  const registry = parts.length > 1 ? parts[0] : 'docker.io'
  const repoTag = parts.length > 1 ? parts.slice(1).join('/') : parts[0]
  const [repository, tag] = repoTag.split(':')
  return {
    imageRef: entry.ref,
    registry,
    repository: repository ?? entry.ref,
    tag: tag ?? null,
    runningDigest: entry.digest ?? null,
    remoteDigest: entry.digest ?? null,
    indexDigest: null,
    platforms: entry.platform ? [entry.platform] : [],
    // Overlaid like every other surface: the controller applies the release rule per user and then
    // folds, and a single-user image that is current with a newer major comes back major-available.
    updateState: overlayRelease(
      updateMap[entry.update ?? ''] ?? null,
      entry.release,
      entry.update ?? '',
    ),
    // The fixture's own object, not one derived from the prototype's major/from/to shorthand: a
    // derivation could only ever say major-available, and the Images tab has to report the same
    // answer for a reference that every other surface reports.
    release: entry.release,
    policySource: entry.policy ? 'label' : 'default',
    failureClass: entry.update === 'registry-auth' ? 'auth' : null,
    failureDetail: entry.update === 'registry-auth' ? 'registry authentication failed' : null,
    lastCheckAt: DEMO_NOW,
    // Every non-auth-failure fixture represents a check that actually resolved a remote digest —
    // a genuine success, not merely an attempt — so lastSuccessAt tracks lastCheckAt for those;
    // the auth-failure fixture never succeeded, matching backend semantics (§9.10.4).
    lastSuccessAt: entry.update === 'registry-auth' ? null : DEMO_NOW,
    usedByServices: [],
    usedByContainers: [],
  }
}

const ALL_IMAGES: Image[] = DL.resources.images.map(toImage)

export function listImagesData(): { items: Image[]; total: number } {
  return { items: ALL_IMAGES, total: ALL_IMAGES.length }
}

// The runs of every workload on this reference, newest first.
export function listImageRefreshHistoryData(imageRef: string): RefreshHistoryList {
  const ref = decodeURIComponent(imageRef)
  const runs = DL.workloads
    .filter(w => w.image === ref)
    .flatMap(refreshRunsOf)
    .sort((a, b) => b.startedAt.localeCompare(a.startedAt))
  return { items: runs, total: runs.length }
}

export function listFailedRefreshHistoryData(): RefreshHistoryList {
  return { items: [], total: 0 }
}
