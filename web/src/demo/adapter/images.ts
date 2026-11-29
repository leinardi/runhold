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

import { relativeToISO } from '../time'
import type { components } from '@/api/types.gen'
import type { DLImageEntry } from '../dataset'
import { DL } from '../dataset'
import { demoConsumers, overlayRelease, parseSize, type Image, type RefreshHistoryList } from './mappers'
import { refreshRunsOf } from './services'

// data.js's lastChecked is "4m ago" for a check that resolved, "failed 6m ago" for one that did not,
// and "not checked" where the policy skipped it. Only a resolved check is also the last success.
function checkTimes(lastChecked: string): Pick<Image, 'lastCheckAt' | 'lastSuccessAt'> {
  if (lastChecked === 'not checked') return { lastCheckAt: null, lastSuccessAt: null }
  const failed = lastChecked.startsWith('failed ')
  const at = relativeToISO(failed ? lastChecked.slice('failed '.length) : lastChecked)
  return { lastCheckAt: at, lastSuccessAt: failed ? null : at }
}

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
  // The repository is what the reference names past its registry host; the registry column is the
  // fixture's own, which for ghcr.io/acme includes the namespace the credential is scoped to.
  const parts = entry.ref.split('/')
  const repoTag = parts.length > 1 ? parts.slice(1).join('/') : parts[0]
  const [repository, tag] = repoTag.split(':')
  const consumers = demoConsumers('image', entry.ref)
  return {
    imageRef: entry.ref,
    registry: entry.registry,
    repository: repository ?? entry.ref,
    tag: tag ?? null,
    runningDigest: entry.running,
    remoteDigest: entry.remote === '—' ? null : entry.remote,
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
    policySource: entry.policySource ?? null,
    failureClass: entry.update === 'registry-auth' ? 'auth' : null,
    failureDetail: entry.update === 'registry-auth' ? (entry.checkError ?? null) : null,
    ...checkTimes(entry.lastChecked),
    sizeBytes: parseSize(entry.size),
    usedByServices: consumers.filter(c => c.type === 'service').map(c => c.id),
    usedByContainers: consumers.filter(c => c.type === 'container').map(c => c.id),
    // Services first, as the controller lists them. demoConsumers names each workload once already,
    // so there is no task container to drop beside its service.
    usedBy: [...consumers.filter(c => c.type === 'service'), ...consumers.filter(c => c.type !== 'service')],
  }
}

const ALL_IMAGES: Image[] = DL.resources.images.map(toImage)

export function listImagesData(): { items: Image[]; total: number } {
  return { items: ALL_IMAGES, total: ALL_IMAGES.length }
}

// A bodyless check is the full sweep (Q-3): one result per demo image as it stands, and the
// counters as the controller's check_all counts them, so the palette's Refresh images reads like the
// real one rather than "0 checked".
export function demoImageSweepData(): components['schemas']['ImageCheckSummary'] {
  const results = ALL_IMAGES.map((img) => ({
    serviceId: img.usedByServices[0] ?? '',
    serviceName: '',
    imageRef: img.imageRef,
    updateState: img.updateState as components['schemas']['ImageCheckResult']['updateState'],
    policySource: 'default' as const,
  }))
  const count = (...states: string[]) => results.filter((result) => states.includes(result.updateState)).length

  return {
    checked: results.length,
    current: count('current'),
    updateAvailable: count('update-available'),
    authFailed: count('auth-failed'),
    pinned: count('pinned', 'semver-pinned'),
    monitor: count('monitor'),
    results,
  }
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
