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

  // A button near the page's right edge opens its refusal leftward, or the hidden tip still widens
  // the page sideways (QA-39).
  it('anchors the refusal tip to its right edge only when asked', () => {
    expect(mountBtn({ disabled: true, reason: 'Configured by file', tipEnd: true }).find('.has-tip').classes())
      .toContain('tip-end')
    expect(mountBtn({ disabled: true, reason: 'Configured by file' }).find('.has-tip').classes())
      .not.toContain('tip-end')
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

  // A Reka trigger wrapping this button (as-child) is handed the emitted value as its click event and
  // reads its button and modifier keys; without the event, the menu it opens never opens.
  it('emits the click with its MouseEvent, as a native button would', async () => {
    const wrapper = mountBtn({})

    await wrapper.find('button').trigger('click')

    expect(wrapper.emitted<[MouseEvent]>('click')?.[0]?.[0]).toBeInstanceOf(MouseEvent)
  })
})

// The class is a hook as much as a style: DetailActionBar's compact sheet dismisses itself on a
// click inside an .act-btn, and decides an aria-disabled one does not count. A rename here would
// leave the phone sheet open behind every action taken from it.
describe('ActionBtn shape', () => {
  it('carries the class the compact action sheet dismisses on', () => {
    expect(mountBtn({}).find('button').classes()).toContain('act-btn')
  })

  it('renders the dense size as its own class rather than a page-local override', () => {
    expect(mountBtn({ size: 'sm' }).find('button').classes()).toContain('act-btn--sm')
    expect(mountBtn({}).find('button').classes()).not.toContain('act-btn--sm')
  })

  // A title describes an action that is available; a reason says why one is refused. The title is
  // only ever the caller's own, so an action with nothing to say carries no attribute at all.
  it('keeps the native title for an available action', () => {
    expect(mountBtn({ title: 'Open the inspect drawer' }).find('button').attributes('title'))
      .toBe('Open the inspect drawer')
    expect(mountBtn({}).find('button').attributes('title')).toBeUndefined()
  })
})
