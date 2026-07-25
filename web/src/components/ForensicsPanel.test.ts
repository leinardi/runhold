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
import ForensicsPanel from './ForensicsPanel.vue'
import { makeTestI18n } from '@/test/i18n'
import type { components } from '@/api/types.gen'

type ServiceForensics = components['schemas']['ServiceForensics']

function mountPanel(forensics: ServiceForensics | null) {
  return mount(ForensicsPanel, { props: { forensics }, global: { plugins: [makeTestI18n()] } })
}

describe('ForensicsPanel', () => {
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
})
