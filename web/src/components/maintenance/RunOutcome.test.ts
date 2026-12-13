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
import { i18n } from '@/i18n'
import RunOutcome from './RunOutcome.vue'

describe('RunOutcome', () => {
  it('names an interrupted run with the warning tone', () => {
    const wrapper = mount(RunOutcome, { props: { outcome: 'interrupted' }, global: { plugins: [i18n] } })
    expect(wrapper.text()).toBe('Interrupted')
    expect(wrapper.classes()).toContain('warn')
  })

  it('names a target never sent and one left unanswered', () => {
    const notStarted = mount(RunOutcome, { props: { outcome: 'notStarted' }, global: { plugins: [i18n] } })
    expect(notStarted.text()).toBe('Not started')
    expect(notStarted.classes()).toContain('skip')
    const unresolved = mount(RunOutcome, { props: { outcome: 'unresolved' }, global: { plugins: [i18n] } })
    expect(unresolved.text()).toBe('Unresolved')
  })
})
