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

import { describe, it, expect } from 'vitest'
import { mount } from '@vue/test-utils'
import ReleaseBadge from './ReleaseBadge.vue'
import { makeTestI18n } from '@/test/i18n'
import type { ReleaseInfo } from '@/lib/releaseStatus'

function release(over: Partial<ReleaseInfo>): ReleaseInfo {
  return {
    status: 'none',
    runningTag: '1.0',
    candidates: [],
    policySource: 'default',
    ...over,
  } as ReleaseInfo
}

function mountBadge(rel?: ReleaseInfo) {
  return mount(ReleaseBadge, {
    props: { release: rel },
    global: { plugins: [makeTestI18n()] },
  })
}

describe('ReleaseBadge', () => {
  it.each([
    ['patch-available', { latestPatch: '3.0.4' }, 'Patch', '3.0.4'],
    ['minor-available', { latestMinor: '5.2.0' }, 'Minor', '5.2.0'],
    ['major-available', { latestMajor: '7.4' }, 'Major', '7.4'],
  ])('renders %s as its kind and version', (status, fields, kind, version) => {
    const w = mountBadge(release({ status: status as ReleaseInfo['status'], ...fields }))

    expect(w.get('.release-badge').text()).toContain(kind)
    expect(w.get('.release-badge__version').text()).toBe(version)
  })

  // Each status names its own version field. Falling back to whichever one happened to be set
  // would show a patch number beside a badge reading Major.
  it('reads the version field the status refers to', () => {
    const w = mountBadge(release({
      status: 'minor-available',
      latestPatch: '5.1.5',
      latestMinor: '5.2.0',
      latestMajor: '6.0.0',
    }))

    expect(w.get('.release-badge__version').text()).toBe('5.2.0')
  })

  // An absent badge is not a claim; these statuses are answers a sentence explains, and a badge is
  // the wrong shape for them.
  it.each(['none', 'check-failed', 'scheme-not-understood', 'digest-pinned', 'disabled'])(
    'renders nothing for %s',
    (status) => {
      expect(mountBadge(release({ status: status as ReleaseInfo['status'] })).find('.release-badge').exists())
        .toBe(false)
    },
  )

  it('renders nothing without a release', () => {
    expect(mountBadge(undefined).find('.release-badge').exists()).toBe(false)
  })

  // A status can name a newer release without the version being known; the kind still is.
  it('renders the kind alone when the version is missing', () => {
    const w = mountBadge(release({ status: 'major-available' }))

    expect(w.get('.release-badge').text()).toContain('Major')
    expect(w.find('.release-badge__version').exists()).toBe(false)
  })

  // Violet --release, never amber: a newly published tag is awareness, not a warning.
  it('says it is informational and adopted through IaC', () => {
    const title = mountBadge(release({ status: 'major-available', latestMajor: '7.4' }))
      .get('.release-badge').attributes('title')

    expect(title).toContain('7.4')
    expect(title).toContain('IaC')
    expect(title).toContain('will not change the tag')
  })
})
