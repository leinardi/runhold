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
import type { MaintenanceRun } from '@/api/maintenance'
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

describe('pruneBlastHeadline', () => {
  it('names categories, nodes, total reclaimable, and offline skips', () => {
    const headline = pruneCopy().pruneBlastHeadline(run([
      { service: 'castor', result: 'would_prune', prune: { containers: { count: 3, spaceReclaimed: 400_000_000 } } },
      { service: 'helios', result: 'failed', detail: 'agent offline' },
    ]))

    expect(headline).toBe('Would delete 3 stopped containers across castor · ~400.0 MB reclaimable · helios skipped: agent offline')
  })

  it('names build cache by the space it holds rather than by a count', () => {
    const headline = pruneCopy().pruneBlastHeadline(run([
      { service: 'castor', result: 'would_prune', prune: { buildCache: { count: 12, spaceReclaimed: 1_800_000_000 } } },
    ]))

    expect(headline).toBe('Would delete 1.8 GB of build cache across castor · ~1.8 GB reclaimable')
  })

  it('reports nothing to prune when no target has anything to remove', () => {
    expect(pruneCopy().pruneBlastHeadline(run([{ service: 'castor', result: 'would_prune' }])))
      .toBe('Nothing to prune on any targeted node.')
  })

  it('says which node was skipped when there is nothing to prune on the rest', () => {
    expect(pruneCopy().pruneBlastHeadline(run([{ service: 'helios', result: 'failed' }])))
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
