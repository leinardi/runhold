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
import ActionBtn from './ActionBtn.vue'

function mountBtn(props: Record<string, unknown>) {
  return mount(ActionBtn, { props: { label: 'Logs', ...props } })
}

describe('ActionBtn blocked state', () => {
  // A blocked action swallows its click. That is only honest if the button also *looks*
  // blocked: on a Compose workload every service-scoped action in the bar is disabled, and
  // a full-opacity button with a pointer cursor that does nothing on click reads as broken
  // rather than unavailable. The dimming itself lives in the Button primitive's
  // [aria-disabled="true"] rules, which jsdom does not resolve — what is asserted here is
  // the hook those rules hang off.
  it('marks a blocked action aria-disabled and emits no click', async () => {
    const wrapper = mountBtn({ disabled: true, reason: 'Open this from an instance' })
    const btn = wrapper.find('button')

    expect(btn.attributes('aria-disabled')).toBe('true')
    await btn.trigger('click')
    expect(wrapper.emitted('click')).toBeUndefined()
  })

  // aria-disabled rather than disabled, so the control keeps its place in the tab order and
  // the reason tooltip stays reachable by keyboard (components/states.md).
  it('leaves a blocked action focusable', () => {
    expect(mountBtn({ disabled: true }).find('button').attributes('disabled')).toBeUndefined()
  })

  it('emits click and carries no aria-disabled when the action is available', async () => {
    const wrapper = mountBtn({})
    const btn = wrapper.find('button')

    expect(btn.attributes('aria-disabled')).toBeUndefined()
    await btn.trigger('click')
    expect(wrapper.emitted('click')).toHaveLength(1)
  })
})
