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

import { describe, expect, it } from 'vitest'
import { defineComponent } from 'vue'
import type { MaintenanceRun, PrunePolicy } from '@/api/maintenance'
import { usePruneCopy } from '@/composables/usePruneCopy'
import { mountWithI18n } from '@/test/mount'

// The composable needs a component to read the locale from, so the tests reach it through one.
// The assertions are the sentences the catalogue now holds, character for character what
// lib/pruneFormat.ts built out of English fragments before.
function pruneCopy(): ReturnType<typeof usePruneCopy> {
  let copy: ReturnType<typeof usePruneCopy> | null = null
  mountWithI18n(defineComponent({
    setup() {
      copy = usePruneCopy()

      return () => null
    },
  }))

  return copy!
}

function run(targets: unknown[]): MaintenanceRun {
  return { targets } as unknown as MaintenanceRun
}

function policy(allImages: boolean): PrunePolicy {
  return { until: '168h', containers: true, networks: true, images: true, buildCache: true, allImages, volumes: false }
}

describe('pruneBlastHeadline', () => {
  // QA-135: the dry run's bytes are a floor (shared layers are left out), so the headline says so.
  it('names categories, nodes, total reclaimable, and offline skips', () => {
    const headline = pruneCopy().pruneBlastHeadline(run([
      { service: 'castor', result: 'would_prune', prune: { containers: { count: 3, spaceReclaimed: 400_000_000 } } },
      { service: 'helios', result: 'failed', detail: 'agent offline' },
    ]), policy(false))

    expect(headline).toBe('Would delete 3 stopped containers across castor · at least 400.0 MB reclaimable · helios skipped: agent offline')
  })

  // A dangling-only policy deletes untagged layers; "unused images" would promise every image no
  // container uses (QA-38). Without a policy to read, the headline cannot narrow it.
  it.each([
    [policy(false), '27 dangling images'],
    [policy(true), '27 unused images'],
    [undefined, '27 unused images'],
  ])('names images by what the policy deletes (%#)', (prunePolicy, want) => {
    const headline = pruneCopy().pruneBlastHeadline(run([
      { service: 'castor', result: 'would_prune', prune: { images: { count: 27, spaceReclaimed: 1_000_000_000 } } },
    ]), prunePolicy)

    expect(headline).toBe(`Would delete ${want} across castor · at least 1.0 GB reclaimable`)
  })

  it('names build cache by the space it holds rather than by a count', () => {
    const headline = pruneCopy().pruneBlastHeadline(run([
      { service: 'castor', result: 'would_prune', prune: { buildCache: { count: 12, spaceReclaimed: 1_800_000_000 } } },
    ]), policy(false))

    expect(headline).toBe('Would delete at least 1.8 GB of build cache across castor · at least 1.8 GB reclaimable')
  })

  it('reports nothing to prune when no target has anything to remove', () => {
    expect(pruneCopy().pruneBlastHeadline(run([{ service: 'castor', result: 'would_prune' }]), policy(false)))
      .toBe('Nothing to prune on any targeted node.')
  })

  it('says which node was skipped when there is nothing to prune on the rest', () => {
    expect(pruneCopy().pruneBlastHeadline(run([{ service: 'helios', result: 'failed' }]), policy(false)))
      .toBe('Nothing to prune · helios skipped: agent offline')
  })
})

describe('prunePolicyNote', () => {
  it('formats age filter, volumes, and image scope', () => {
    expect(pruneCopy().prunePolicyNote({ until: '168h', containers: true, networks: true, images: true, buildCache: true, allImages: false, volumes: false }))
      .toBe('Policy: only objects unused ≥ 168h · named volumes excluded · dangling images only')
  })

  it('falls back to no-age-filter and inclusive wording', () => {
    expect(pruneCopy().prunePolicyNote({ containers: true, networks: true, images: true, buildCache: true, allImages: true, volumes: true }))
      .toBe('Policy: only objects no age filter · named volumes included · all unused images')
  })
})
