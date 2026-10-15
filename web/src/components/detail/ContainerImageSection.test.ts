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
import ContainerImageSection from './ContainerImageSection.vue'
import { makeContainer } from '@/test/fixtures'
import { mountWithI18n } from '@/test/mount'

const FULL = 'jellyfin/jellyfin@sha256:7d10ba22c9e1f0aa4b81c2d3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d191fe'

function mountSection(repoDigests: string[]) {
  return mountWithI18n(ContainerImageSection, {
    props: { container: makeContainer({ imageRef: 'jellyfin/jellyfin:10.9', repoDigests }), hasDigestDrift: false },
  })
}

describe('ContainerImageSection', () => {
  // containers.md, Image: image ref, image ID, platform, repo digests.
  it('labels the image reference as Reference', () => {
    const keys = mountSection([]).findAll('.kv .k').map((k) => k.text())

    expect(keys).toEqual(['Reference', 'Image ID', 'Platform'])
  })

  it('cuts a long repo digest and marks the cut, and shows a short one as it is', () => {
    const chips = mountSection([FULL, 'jellyfin@sha256:7d10…91fe']).findAll('.speckip').map((c) => c.text())

    expect(chips).toEqual([`${FULL.slice(0, 40)}…`, 'jellyfin@sha256:7d10…91fe'])
  })
})
