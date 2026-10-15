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
import SettingsAppearanceSection from './SettingsAppearanceSection.vue'
import { mountWithI18n } from '@/test/mount'

describe('SettingsAppearanceSection', () => {
  // accessibility.md: every input has a programmatically associated label.
  it('names the Reduce motion switch and reports its state', async () => {
    const wrapper = mountWithI18n(SettingsAppearanceSection, { props: { reducedMotion: true } })
    const toggle = wrapper.get('[role="switch"]')

    expect(toggle.attributes('aria-label')).toBe('Reduce motion')
    expect(toggle.attributes('aria-checked')).toBe('true')

    await toggle.trigger('click')
    expect(wrapper.emitted('toggleReducedMotion')).toHaveLength(1)
  })
})
