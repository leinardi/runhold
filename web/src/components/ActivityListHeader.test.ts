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
import { mount } from '@vue/test-utils'
import ActivityListHeader from './ActivityListHeader.vue'
import { makeTestI18n } from '@/test/i18n'

describe('ActivityListHeader', () => {
  it('renders the canonical compact headings without a UTC badge', () => {
    const wrapper = mount(ActivityListHeader, {
      props: { compact: true },
      global: { plugins: [makeTestI18n()] },
    })

    expect(wrapper.text()).toContain('When')
    expect(wrapper.text()).not.toContain('UTC')
    expect(wrapper.find('.tz-badge').exists()).toBe(false)
  })
})
