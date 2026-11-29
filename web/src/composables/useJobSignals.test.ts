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

import { describe, it, expect, vi, beforeEach, onTestFinished } from 'vitest'
import { defineComponent, ref } from 'vue'
import { flushPromises } from '@vue/test-utils'
import { useJobSignals } from './useJobSignals'
import type { Job, MaintenanceRun, TargetResult } from '@/api/maintenance'
import { makeJob, makeRun } from '@/test/fixtures'
import { mountWithQuery } from '@/test/mountQuery'

const mocks = vi.hoisted(() => ({
  images: [] as Record<string, unknown>[],
}))

vi.mock('@/api/images', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/images')>()),
  listImages: vi.fn(() => Promise.resolve({ items: mocks.images, total: mocks.images.length })),
}))

function target(overrides: Partial<TargetResult>): TargetResult {
  return { image: 'redis:7.2', result: 'updated', durationMs: 0, ...overrides }
}

async function signalsOf(job: Job, run?: MaintenanceRun) {
  let signals: ReturnType<typeof useJobSignals> | undefined
  mountWithQuery(defineComponent({
    setup() { signals = useJobSignals(ref(job), ref(run)) },
    template: '<div/>',
  }))
  await flushPromises()
  return signals!.value.map(sig => `${sig.title} ${sig.body}`)
}

const AUTH_FAILED = target({
  targetName: 'internal-api',
  image: 'ghcr.io/acme/internal-api:2.4',
  result: 'failed',
  detail: 'registry auth failed',
})

// docs/features/ui/maintenance.md, State signals: a signal names what it is about — the failing run,
// and for a registry failure the registry, the error, the target and where to fix it.
describe('useJobSignals', () => {
  beforeEach(() => {
    mocks.images = [{
      imageRef: 'ghcr.io/acme/internal-api:2.4',
      registry: 'ghcr.io/acme',
      failureDetail: '401 — token expired for ghcr.io/acme',
    }]
  })

  it('names the failed run by its start and each failing target by its detail', async () => {
    const tz = process.env.TZ
    process.env.TZ = 'Asia/Tokyo'
    onTestFinished(() => {
      if (tz === undefined) delete process.env.TZ
      else process.env.TZ = tz
    })
    const run = makeRun({
      status: 'failed',
      startedAt: '2026-06-03T02:00:04Z',
      targets: [target({ targetName: 'web', result: 'updated' }), AUTH_FAILED],
    })

    expect((await signalsOf(makeJob(), run))[0]).toBe(
      'Last run failed. The run at 2026-06-03 11:00 finished with failures — registry auth failed for internal-api. '
      + 'Per-target results are in the last-run outcome below.',
    )
  })

  it('still names the failed run when no target says why', async () => {
    const tz = process.env.TZ
    process.env.TZ = 'Asia/Tokyo'
    onTestFinished(() => {
      if (tz === undefined) delete process.env.TZ
      else process.env.TZ = tz
    })
    const run = makeRun({ status: 'failed', startedAt: '2026-06-03T02:00:04Z', targets: [] })

    expect(await signalsOf(makeJob(), run)).toEqual([
      'Last run failed. The run at 2026-06-03 11:00 finished with failures. Per-target results are in the last-run outcome below.',
    ])
  })

  it('names the registry and its error from the failing target\'s Images record', async () => {
    const run = makeRun({ status: 'partial', targets: [AUTH_FAILED] })

    expect(await signalsOf(makeJob(), run)).toEqual([
      'Registry authentication is failing. Runhold can\'t authenticate to ghcr.io/acme (401 — token expired for ghcr.io/acme), '
      + 'so internal-api can\'t be checked or refreshed. Runs will keep reporting it as failed until the token is rotated in '
      + 'Settings → Registries.',
    ])
  })

  // The run report carries only the image; with no Images record there is no registry to name, and
  // the signal still says which target and where to fix it rather than disappearing.
  it('names only the target when the image has no Images record', async () => {
    mocks.images = []
    const run = makeRun({ status: 'partial', targets: [AUTH_FAILED] })

    expect(await signalsOf(makeJob(), run)).toEqual([
      'Registry authentication is failing. Runhold can\'t authenticate to the registry, so internal-api can\'t be checked or '
      + 'refreshed. Runs will keep reporting it as failed until the token is rotated in Settings → Registries.',
    ])
  })

  it('raises one registry signal per registry', async () => {
    mocks.images.push({ imageRef: 'dhi.io/traefik:3', registry: 'dhi.io', failureDetail: null })
    const run = makeRun({
      status: 'partial',
      targets: [
        AUTH_FAILED,
        { ...AUTH_FAILED, targetName: 'billing' },
        { ...AUTH_FAILED, targetName: 'traefik', image: 'dhi.io/traefik:3' },
      ],
    })

    const signals = await signalsOf(makeJob(), run)

    expect(signals).toHaveLength(2)
    expect(signals[0]).toContain('so internal-api, billing can\'t be checked')
    expect(signals[1]).toContain('Runhold can\'t authenticate to dhi.io, so traefik can\'t be checked')
  })

  it('raises nothing for a job whose last run completed', async () => {
    expect(await signalsOf(makeJob(), makeRun({ status: 'completed', targets: [target({})] }))).toEqual([])
  })
})
