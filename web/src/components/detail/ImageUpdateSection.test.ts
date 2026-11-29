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
import type { Service } from '@/api/services'
import type { Workload } from '@/api/workloads'
import { formatDigest } from '@/lib/digest'
import { mountWithI18n } from '@/test/mount'
import ImageUpdateSection from './ImageUpdateSection.vue'

const OLD = 'sha256:' + '1'.repeat(64)
const NEW = 'sha256:' + '2'.repeat(64)
const NEWER = 'sha256:' + '3'.repeat(64)

// The payloads of the projection's QA-191 tests (api/workloads/tests/running_digests.rs): the
// service declared on NEW, its running tasks, Docker's rollout state and the update state.
function mountSection(
  runningDigests: { digest: string; count: number }[],
  rolloutState: string,
  updateState: string,
  remoteDigest: string,
) {
  const service = { imageRef: 'api:stable', imageDigest: NEW, updateState, remoteDigest } as unknown as Service
  const workload = {
    replicasRunning: runningDigests.reduce((sum, entry) => sum + entry.count, 0),
    runningDigests,
    rolloutState,
    refreshBlockedReason: null,
  } as unknown as Workload

  return mountWithI18n(ImageUpdateSection, { props: { service, workload, refresh: { disabled: false } } })
}

function lines(wrapper: ReturnType<typeof mountWithI18n>) {
  return wrapper.findAll('.digline').map(line => line.text())
}

describe('ImageUpdateSection (QA-191)', () => {
  it('reads the old digest and the rollout while the new task is pending', () => {
    const wrapper = mountSection([{ digest: OLD, count: 1 }], 'updating', 'current', NEW)

    expect(lines(wrapper)).toEqual([
      'Declaredapi:stable',
      `Running${formatDigest(OLD)}`,
      'RolloutRolling out',
    ])
  })

  it('lists both digests while old and new tasks run side by side', () => {
    const wrapper = mountSection([{ digest: NEW, count: 2 }, { digest: OLD, count: 1 }], 'updating', 'current', NEW)

    expect(lines(wrapper)).toEqual([
      'Declaredapi:stable',
      `Running 1 of 2${formatDigest(NEW)}2 tasks`,
      `Running 2 of 2${formatDigest(OLD)}1 task`,
      'RolloutRolling out',
    ])
  })

  it('reads current with no rollout once settled on the registry digest', () => {
    const wrapper = mountSection([{ digest: NEW, count: 2 }], 'completed', 'current', NEW)

    expect(lines(wrapper)).toEqual(['Declaredapi:stable', `Running${formatDigest(NEW)}`])
    expect(wrapper.find('.um').text()).toBe(wrapper.vm.$t('workloads.detail.updateNote.current'))
  })

  it('reads update available with no rollout once settled behind the registry', () => {
    const wrapper = mountSection([{ digest: NEW, count: 2 }], 'completed', 'update-available', NEWER)

    expect(lines(wrapper)).toEqual([
      'Declaredapi:stable',
      `Running${formatDigest(NEW)}`,
      `Remote${formatDigest(NEWER)}`,
    ])
  })

  // Running is never the declared digest: with no running task's digest to show, it is the spec's.
  it('labels the declared digest Spec when no running digest is reported', () => {
    const service = { imageRef: 'api:stable', imageDigest: NEW, updateState: 'current', remoteDigest: NEW } as unknown as Service
    const workload = { replicasRunning: 1, rolloutState: null, refreshBlockedReason: null } as unknown as Workload
    const wrapper = mountWithI18n(ImageUpdateSection, { props: { service, workload, refresh: { disabled: false } } })

    expect(lines(wrapper)).toEqual(['Declaredapi:stable', `Spec${formatDigest(NEW)}`])
  })
})
