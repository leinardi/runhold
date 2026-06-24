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
import DriftBadge from './DriftBadge.vue'
import { makeTestI18n } from '@/test/i18n'

function badgeText(type: string): string {
  return mount(DriftBadge, { props: { type }, global: { plugins: [makeTestI18n()] } }).find('.drift-badge').text().trim()
}

describe('DriftBadge config computed', () => {
  it('image-digest-drift → drift class + Digest drift label', () => {
    const w = mount(DriftBadge, { props: { type: 'image-digest-drift' }, global: { plugins: [makeTestI18n()] } })
    expect(w.find('.drift-badge').classes()).toContain('drift-badge--drift')
    expect(badgeText('image-digest-drift')).toBe('Digest drift')
  })

  it('image-drift → same as image-digest-drift', () => {
    const w = mount(DriftBadge, { props: { type: 'image-drift' }, global: { plugins: [makeTestI18n()] } })
    expect(w.find('.drift-badge').classes()).toContain('drift-badge--drift')
  })

  it('rollback-detected → rollback class', () => {
    const w = mount(DriftBadge, { props: { type: 'rollback-detected' }, global: { plugins: [makeTestI18n()] } })
    expect(w.find('.drift-badge').classes()).toContain('drift-badge--rollback')
    expect(badgeText('rollback-detected')).toBe('Rollback detected')
  })

  it('rollback → same as rollback-detected', () => {
    const w = mount(DriftBadge, { props: { type: 'rollback' }, global: { plugins: [makeTestI18n()] } })
    expect(w.find('.drift-badge').classes()).toContain('drift-badge--rollback')
  })

  it('unmanaged-resource → unmanaged class', () => {
    const w = mount(DriftBadge, { props: { type: 'unmanaged-resource' }, global: { plugins: [makeTestI18n()] } })
    expect(w.find('.drift-badge').classes()).toContain('drift-badge--unmanaged')
    expect(badgeText('unmanaged-resource')).toBe('Unmanaged')
  })

  it('unmanaged → same as unmanaged-resource', () => {
    const w = mount(DriftBadge, { props: { type: 'unmanaged' }, global: { plugins: [makeTestI18n()] } })
    expect(w.find('.drift-badge').classes()).toContain('drift-badge--unmanaged')
  })

  it('agent-offline → agent class', () => {
    const w = mount(DriftBadge, { props: { type: 'agent-offline' }, global: { plugins: [makeTestI18n()] } })
    expect(w.find('.drift-badge').classes()).toContain('drift-badge--agent')
    expect(badgeText('agent-offline')).toBe('Agent offline')
  })

  it('orphaned-compose-container → orphaned class', () => {
    const w = mount(DriftBadge, { props: { type: 'orphaned-compose-container' }, global: { plugins: [makeTestI18n()] } })
    expect(w.find('.drift-badge').classes()).toContain('drift-badge--orphaned')
    expect(badgeText('orphaned-compose-container')).toBe('Orphaned container')
  })

  it('orphaned → same as orphaned-compose-container', () => {
    const w = mount(DriftBadge, { props: { type: 'orphaned' }, global: { plugins: [makeTestI18n()] } })
    expect(w.find('.drift-badge').classes()).toContain('drift-badge--orphaned')
  })

  it('unknown type → unmanaged class and label is the type string', () => {
    const w = mount(DriftBadge, { props: { type: 'some-custom-drift' }, global: { plugins: [makeTestI18n()] } })
    expect(w.find('.drift-badge').classes()).toContain('drift-badge--unmanaged')
    expect(badgeText('some-custom-drift')).toBe('some-custom-drift')
  })
})
