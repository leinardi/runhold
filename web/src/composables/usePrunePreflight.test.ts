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

import { describe, it, expect, vi, beforeEach } from 'vitest'
import { defineComponent, ref } from 'vue'
import { flushPromises } from '@vue/test-utils'
import { usePrunePreflight } from '@/composables/usePrunePreflight'
import type { NodePrunePlan, PrunePolicy } from '@/api/maintenance'
import { mountWithQuery } from '@/test/mountQuery'

const api = vi.hoisted(() => ({ prunePlanForNode: vi.fn() }))

vi.mock('@/api/mutations', () => ({ prunePlanForNode: api.prunePlanForNode }))

const policy: PrunePolicy = {
  until: '24h',
  containers: true,
  networks: true,
  images: true,
  buildCache: true,
  allImages: false,
  volumes: false,
}

function plan(overrides: Partial<NodePrunePlan> = {}): NodePrunePlan {
  return { image: '', result: 'would_prune', durationMs: 0, detail: '3 containers, 1.2 GB', prunePolicy: policy, ...overrides }
}

function mountComposable(enabled = ref(true)) {
  let result!: ReturnType<typeof usePrunePreflight>
  mountWithQuery(defineComponent({
    setup() {
      result = usePrunePreflight('node-1', enabled)
      return () => null
    },
  }))
  return result
}

beforeEach(() => {
  api.prunePlanForNode.mockReset()
})

describe('usePrunePreflight', () => {
  // The plan dispatches to an admin-only, audited agent action: a false gate must mean no request.
  it('never requests a plan while disabled', async () => {
    mountComposable(ref(false))
    await flushPromises()

    expect(api.prunePlanForNode).not.toHaveBeenCalled()
  })

  it('leads the confirmation with the plan, then the policy it followed', async () => {
    api.prunePlanForNode.mockResolvedValue(plan())

    const preflight = mountComposable()
    await flushPromises()

    expect(api.prunePlanForNode).toHaveBeenCalledWith('node-1')
    expect(preflight.pruneWhatWillHappen.value.map((line) => line.kind)).toEqual(['destructive', 'info', 'info', 'info'])
    expect(preflight.pruneWhatWillHappen.value[0]!.text).toBe('3 containers, 1.2 GB')
    expect(preflight.pruneWhatWillHappen.value[1]!.text).toContain('unused ≥ 24h')
  })

  // A failed preview's detail is an error string, not a deletion plan.
  it('says the plan is unknown when the preview failed', async () => {
    api.prunePlanForNode.mockResolvedValue(plan({ result: 'failed', detail: 'agent offline' }))

    const preflight = mountComposable()
    await flushPromises()

    expect(preflight.pruneWhatWillHappen.value[0]!.text).toContain('No preview is available')
    expect(preflight.pruneWhatWillHappen.value.some((line) => line.text.includes('agent offline'))).toBe(false)
  })

  // An absent preview disables nothing: the confirmation still describes the prune, without a plan.
  it('describes the prune without a plan or policy when no preview loaded', async () => {
    api.prunePlanForNode.mockRejectedValue(new Error('boom'))

    const preflight = mountComposable()
    await flushPromises()

    expect(preflight.prunePlanErrored.value).toBe(true)
    expect(preflight.pruneErrorMsg.value).toBe('boom')
    expect(preflight.pruneWhatWillHappen.value.map((line) => line.kind)).toEqual(['destructive', 'info', 'info'])
  })
})
