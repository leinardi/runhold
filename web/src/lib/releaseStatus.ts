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

import type { components } from '@/api/types.gen'

export type ReleaseInfo = components['schemas']['ReleaseInfo']

type ReleaseStatus = ReleaseInfo['status']

// The message groups are keyed by status, so the key is built from the value the API sent rather
// than written out at each call site. Kept in one place because several surfaces (the workload and
// container detail panels, later the Images tab) must name the same state the same way.
const STATUS_KEY: Record<ReleaseStatus, string> = {
  'none': 'none',
  'patch-available': 'patchAvailable',
  'minor-available': 'minorAvailable',
  'major-available': 'majorAvailable',
  'scheme-not-understood': 'schemeNotUnderstood',
  'check-failed': 'checkFailed',
  'digest-pinned': 'digestPinned',
  'disabled': 'disabled',
}

// A status this build has no message for is possible: the browser can outlive a controller upgrade
// that added one. Returning null lets the caller show the raw value rather than a key.
function statusKey(status: string | undefined): string | null {
  if (!status) return null

  return STATUS_KEY[status as ReleaseStatus] ?? null
}

// releaseStatusLabelKey names the state in as few words as fit a badge or a KV row.
export function releaseStatusLabelKey(status: string | undefined): string | null {
  const key = statusKey(status)

  return key ? `badges.release.${key}.label` : null
}

// releasePillLabelKey names the state in the Images tab's Release pill: a narrow column beside the
// update state, so it takes the shortest wording ("Current", "Check failed") and the panels keep
// theirs, which read as part of a sentence.
export function releasePillLabelKey(status: string | undefined): string | null {
  const key = statusKey(status)

  return key ? `resources.images.release.${key}` : null
}

// releaseStatusNoteKey explains, in a sentence, a state that has no candidates to list — nothing
// newer published, a tag scheme Runhold does not read, a check that failed, detection turned off.
// The available states have no note: their chips are the answer.
export function releaseStatusNoteKey(status: string | undefined): string | null {
  switch (status) {
    case 'none':
    case 'scheme-not-understood':
    case 'check-failed':
    case 'digest-pinned':
    case 'disabled':
      return `workloads.detail.release.${statusKey(status)}`
    default:
      return null
  }
}

// The newest tag a newer-version status names, read from the field that status refers to. The API
// reports one per kind, so there is no single "latest" to fall back on — reading the wrong one would
// name a patch version beside a badge that says Major.
const LATEST: Partial<Record<ReleaseStatus, (release: ReleaseInfo) => string | null | undefined>> = {
  'patch-available': (r) => r.latestPatch,
  'minor-available': (r) => r.latestMinor ?? r.latestPatch,
  'major-available': (r) => r.latestMajor ?? r.latestMinor ?? r.latestPatch,
}

/** The newest version a release names, or null when its status names none. */
export function releaseLatestTag(release: ReleaseInfo | undefined): string | null {
  const pick = release ? LATEST[release.status] : undefined

  return (pick && release ? pick(release) : null) ?? null
}
