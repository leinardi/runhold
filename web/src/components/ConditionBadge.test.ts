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
import ConditionBadge from './ConditionBadge.vue'
import { makeTestI18n } from '@/test/i18n'

function badgeText(type: string): string {
  return mount(ConditionBadge, { props: { type }, global: { plugins: [makeTestI18n()] } }).find('.badge').text().trim()
}

function badgeClasses(type: string): string[] {
  return mount(ConditionBadge, { props: { type }, global: { plugins: [makeTestI18n()] } }).find('.badge').classes()
}

describe('ConditionBadge', () => {
  it('image-digest-drift → drift class + Digest drift label', () => {
    expect(badgeClasses('image-digest-drift')).toContain('drift')
    expect(badgeText('image-digest-drift')).toBe('Digest drift')
  })

  it('image-drift → same as image-digest-drift', () => {
    expect(badgeClasses('image-drift')).toContain('drift')
  })

  it('rollback-detected → rollback class', () => {
    expect(badgeClasses('rollback-detected')).toContain('rollback')
    expect(badgeText('rollback-detected')).toBe('Rollback detected')
  })

  it('rollback → same as rollback-detected', () => {
    expect(badgeClasses('rollback')).toContain('rollback')
  })

  it('unmanaged-resource → unmanaged class', () => {
    expect(badgeClasses('unmanaged-resource')).toContain('unmanaged')
    expect(badgeText('unmanaged-resource')).toBe('Unmanaged')
  })

  it('unmanaged → same as unmanaged-resource', () => {
    expect(badgeClasses('unmanaged')).toContain('unmanaged')
  })

  it('agent-offline → agent class', () => {
    expect(badgeClasses('agent-offline')).toContain('agent')
    expect(badgeText('agent-offline')).toBe('Agent offline')
  })

  it('orphaned-compose-container → orphaned class', () => {
    expect(badgeClasses('orphaned-compose-container')).toContain('orphaned')
    expect(badgeText('orphaned-compose-container')).toBe('Orphaned container')
  })

  it('orphaned → same as orphaned-compose-container', () => {
    expect(badgeClasses('orphaned')).toContain('orphaned')
  })

  it('unknown type → unmanaged class and label is the type string', () => {
    expect(badgeClasses('some-unknown-condition')).toContain('unmanaged')
    expect(badgeText('some-unknown-condition')).toBe('some-unknown-condition')
  })
})
