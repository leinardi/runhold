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

import { describe, it, expect, onTestFinished } from 'vitest'
import { mount } from '@vue/test-utils'
import ForensicsPanel from './ForensicsPanel.vue'
import { makeTestI18n } from '@/test/i18n'
import type { components } from '@/api/types.gen'

type ServiceForensics = components['schemas']['ServiceForensics']

function mountPanel(forensics: ServiceForensics | null) {
  return mount(ForensicsPanel, { props: { forensics }, global: { plugins: [makeTestI18n()] } })
}

describe('ForensicsPanel', () => {
  // QA-159: the window printed raw ISO UTC where the rest of the page reads local time.
  it('prints the window in the viewer\'s timezone, and an open end as a dash', () => {
    const tz = process.env.TZ
    process.env.TZ = 'Asia/Tokyo'
    onTestFinished(() => {
      if (tz === undefined) delete process.env.TZ
      else process.env.TZ = tz
    })
    const wrapper = mountPanel({
      declaredRef: 'nginx:1.27',
      resolvedDigest: 'sha256:abc',
      updateState: 'rollback_started',
      rollback: true,
      rollbackPhase: 'started',
      lastStart: '2026-11-24T16:14:16Z',
      lastEnd: null,
    })
    const window = wrapper.findAll('.v').find(v => v.text().includes('→'))
    expect(window?.text()).toBe('11/25/2026, 1:14:16 AM → —')
  })

  it('null forensics → empty-state message, no Updating badge', () => {
    const wrapper = mountPanel(null)
    expect(wrapper.text()).toContain('No update or rollback history')
    expect(wrapper.text()).not.toContain('Updating')
  })

  it('non-null forensics with no updateState and no rollback (stable service) → empty-state message', () => {
    const wrapper = mountPanel({ declaredRef: 'nginx:1.27', resolvedDigest: 'sha256:abc' })
    expect(wrapper.text()).toContain('No update or rollback history')
    expect(wrapper.text()).not.toContain('Updating')
  })

  it('updateState=completed, no rollback → Complete badge, not Updating', () => {
    const wrapper = mountPanel({
      declaredRef: 'nginx:1.27',
      resolvedDigest: 'sha256:abc',
      updateState: 'completed',
    })
    expect(wrapper.text()).not.toContain('Updating')
  })

  it('updateState=updating → Updating badge', () => {
    const wrapper = mountPanel({
      declaredRef: 'nginx:1.27',
      resolvedDigest: 'sha256:abc',
      updateState: 'updating',
    })
    expect(wrapper.text()).toContain('Updating')
  })

  it('rollback in progress → rollback badge, panel rendered', () => {
    const wrapper = mountPanel({
      declaredRef: 'nginx:1.27',
      resolvedDigest: 'sha256:abc',
      updateState: 'rollback_started',
      rollback: true,
      rollbackPhase: 'started',
    })
    expect(wrapper.text()).toContain('Rollback detected')
    expect(wrapper.text()).not.toContain('No update or rollback history')
  })

  it('rollbackPhase=started → Updating status badge, not Paused', () => {
    const wrapper = mountPanel({
      declaredRef: 'nginx:1.27',
      resolvedDigest: 'sha256:abc',
      updateState: 'rollback_started',
      rollback: true,
      rollbackPhase: 'started',
    })
    expect(wrapper.text()).toContain('Updating')
    expect(wrapper.text()).not.toContain('Paused')
  })

  it('rollbackPhase=paused → Paused status badge', () => {
    const wrapper = mountPanel({
      declaredRef: 'nginx:1.27',
      resolvedDigest: 'sha256:abc',
      updateState: 'rollback_paused',
      rollback: true,
      rollbackPhase: 'paused',
    })
    expect(wrapper.text()).toContain('Paused')
  })

  it('rollbackPhase=completed → Running status badge, not Paused', () => {
    const wrapper = mountPanel({
      declaredRef: 'nginx:1.27',
      resolvedDigest: 'sha256:abc',
      updateState: 'rollback_completed',
      rollback: true,
      rollbackPhase: 'completed',
    })
    expect(wrapper.text()).not.toContain('Paused')
  })

  // The services row holds only the current rollout state, so a panel reading it alone shows a
  // completed rollback and never says the update paused first. The sequence is what the detail
  // endpoint carries for exactly that reason.
  it('lists the rollout states the service passed through, newest first', () => {
    const wrapper = mountPanel({
      declaredRef: 'nginx:1.27',
      resolvedDigest: 'sha256:abc',
      updateState: 'rollback_completed',
      rollback: true,
      rollbackPhase: 'completed',
      transitions: [
        { state: 'rollback_completed', previousState: 'rollback_started', occurredAt: '2026-01-02T15:03:00Z' },
        { state: 'rollback_started', previousState: 'paused', occurredAt: '2026-01-02T15:02:00Z' },
        {
          state: 'paused',
          previousState: 'updating',
          message: 'update paused due to failure',
          occurredAt: '2026-01-02T15:01:00Z',
        },
        { state: 'updating', occurredAt: '2026-01-02T15:00:00Z' },
      ],
    } as ServiceForensics)

    const rows = wrapper.findAll('.transition-row')
    expect(rows).toHaveLength(4)
    expect(rows[0]!.text()).toContain('rollback_started → rollback_completed')
    expect(rows[2]!.text()).toContain('update paused due to failure')

    // The first state a service was ever seen in has nothing before it, so it stands alone rather
    // than being rendered as an arrow from nowhere.
    expect(rows[3]!.text()).toContain('updating')
    expect(rows[3]!.text()).not.toContain('→')
  })

  it('renders no history section for a service that has none', () => {
    const wrapper = mountPanel({
      declaredRef: 'nginx:1.27',
      resolvedDigest: 'sha256:abc',
      updateState: 'completed',
      rollback: false,
    } as ServiceForensics)

    expect(wrapper.find('.transitions').exists()).toBe(false)
  })

  // QA-100: no previous image reads as the absent-value dash, not as an empty cell.
  it('shows a dash for the previous spec when there is none', () => {
    const wrapper = mountPanel({ declaredRef: 'nginx:1.27', resolvedDigest: 'sha256:abc', updateState: 'completed' })

    const keys = wrapper.findAll('.forensic .k')
    const idx = keys.findIndex((k) => k.text() === 'Previous spec')
    expect(wrapper.findAll('.forensic > .v')[idx]!.text()).toBe('—')
  })
})
