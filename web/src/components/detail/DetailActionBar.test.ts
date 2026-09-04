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

import { describe, it, expect, vi, afterEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { h } from 'vue'
import DetailActionBar from './DetailActionBar.vue'
import { makeTestI18n } from '@/test/i18n'
import { COMPACT_QUERY } from '@/composables/useMediaQuery'

// jsdom has no matchMedia at all, so a viewport has to be declared rather than measured.
function setViewport(compact: boolean) {
  vi.stubGlobal('matchMedia', (query: string) => ({
    matches: compact && query === COMPACT_QUERY,
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
  }))
}

// A page writes its bar once and repeats its one safe action in the primary slot — the wide bar
// renders the default slot alone, in the order the page wrote it.
function mountBar() {
  return mount(DetailActionBar, {
    props: { label: 'Actions for api' },
    slots: {
      primary: () => h('button', { class: 'act-btn' }, 'Logs'),
      default: () => [
        h('span', { class: 'detail-actionbar__wide-copy' }, [h('button', { class: 'act-btn' }, 'Logs')]),
        h('button', { class: 'act-btn' }, 'Restart'),
        h('button', { class: 'act-btn', 'aria-disabled': 'true' }, 'Terminal'),
        h('button', { class: 'act-btn' }, 'Remove'),
      ],
    },
    global: { plugins: [makeTestI18n()] },
    attachTo: document.body,
  })
}

describe('DetailActionBar', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('is one row of every action on a wide viewport', () => {
    setViewport(false)

    const wrapper = mountBar()

    const bar = wrapper.get('[role="toolbar"]')
    expect(bar.classes()).not.toContain('detail-actionbar--fixed')
    expect(bar.text()).toContain('Restart')
    expect(bar.text()).toContain('Remove')

    // The page's own order, not the component's: the primary slot is a mobile affordance and must
    // not reorder a bar the phone layout has no business touching.
    expect(bar.findAll('.act-btn')).toHaveLength(4)

    // Nothing is hidden behind anything, so there is no overflow to open.
    expect(wrapper.text()).not.toContain('More actions')

    wrapper.unmount()
  })

  // viewports.md's Action bar rule: a fixed bottom bar exposing the primary safe action, the rest
  // in a menu. A detail page is long, and an action bar that scrolled away with the header would be
  // unreachable exactly when the operator wants it.
  it('pins one safe action to the bottom on a phone and puts the rest behind More actions', async () => {
    setViewport(true)

    const wrapper = mountBar()
    await flushPromises()

    // Teleported to the body, out of the sticky header band whose backdrop-filter would otherwise
    // become the containing block for anything fixed inside it.
    const bar = document.body.querySelector<HTMLElement>('[role="toolbar"]')!
    expect(bar).toBeTruthy()
    expect(bar.className).toContain('detail-actionbar--fixed')

    // Only the safe one is exposed: a bar above the thumb is the easiest thing on the screen to
    // press by accident.
    expect(bar.textContent).toContain('Logs')
    expect(bar.textContent).not.toContain('Restart')
    expect(bar.textContent).not.toContain('Remove')

    bar.querySelector<HTMLElement>('.detail-actionbar__more')!.click()
    await flushPromises()

    // The sheet is portalled to the body, so it is read from the document rather than the wrapper.
    const sheet = document.body.textContent ?? ''
    expect(sheet).toContain('Restart')
    expect(sheet).toContain('Remove')

    wrapper.unmount()
  })

  // The bar floats over the page; without the reserved room the last section of a detail page sits
  // under it and cannot be read. Marked on <body> rather than with a spacer element, because this
  // component renders inside the sticky header band and a spacer there would open a gap under the
  // header instead of at the end of the content.
  it('reserves the page room the fixed bar covers, and gives it back', () => {
    setViewport(true)

    const wrapper = mountBar()

    expect(document.body.classList.contains('has-fixed-actionbar')).toBe(true)

    wrapper.unmount()

    expect(document.body.classList.contains('has-fixed-actionbar')).toBe(false)
  })

  it('reserves no room on a wide viewport, where the bar sits in the page', () => {
    setViewport(false)

    const wrapper = mountBar()

    expect(document.body.classList.contains('has-fixed-actionbar')).toBe(false)

    wrapper.unmount()
  })

  // The sheet is a modal above the runtime drawer in the stacking order, so a drawer opened from a
  // sheet still on screen would mount behind its scrim: invisible, with focus trapped in front of
  // it. The sheet has to be gone before the action it triggered opens anything.
  it('closes itself when an action in it is taken', async () => {
    setViewport(true)

    const wrapper = mountBar()
    await flushPromises()

    const bar = document.body.querySelector<HTMLElement>('[role="toolbar"]')!
    bar.querySelector<HTMLElement>('.detail-actionbar__more')!.click()
    await flushPromises()

    const restart = [...document.querySelectorAll<HTMLElement>('.detail-actionsheet__list .act-btn')]
      .find((button) => button.textContent?.includes('Restart'))
    expect(restart).toBeTruthy()

    restart!.click()
    await flushPromises()

    expect(document.querySelector('.detail-actionsheet__list')).toBeNull()

    wrapper.unmount()
  })

  // A blocked action is not an action. ActionBtn renders those as aria-disabled buttons that still
  // receive the click and do nothing, and the tooltip saying why is a hover affordance a touch
  // operator never sees — dismissing the sheet would answer the tap with nothing at all.
  it('stays open when a blocked action is tapped', async () => {
    setViewport(true)

    const wrapper = mountBar()
    await flushPromises()

    const bar = document.body.querySelector<HTMLElement>('[role="toolbar"]')!
    bar.querySelector<HTMLElement>('.detail-actionbar__more')!.click()
    await flushPromises()

    const blocked = [...document.querySelectorAll<HTMLElement>('.detail-actionsheet__list .act-btn')]
      .find((button) => button.textContent?.includes('Terminal'))
    blocked!.click()
    await flushPromises()

    expect(document.querySelector('.detail-actionsheet__list')).not.toBeNull()

    wrapper.unmount()
  })

  // The page repeats its primary action so the wide bar keeps its own order; the sheet already has
  // that action pinned above it in the fixed bar, so the copy is marked and the stylesheet hides it
  // there. jsdom applies no scoped CSS, so what is asserted is the marking the rule keys off.
  it('marks the repeated primary action so the sheet does not show it twice', async () => {
    setViewport(true)

    const wrapper = mountBar()
    await flushPromises()

    const bar = document.body.querySelector<HTMLElement>('[role="toolbar"]')!
    bar.querySelector<HTMLElement>('.detail-actionbar__more')!.click()
    await flushPromises()

    expect(document.querySelector('.detail-actionsheet__list .detail-actionbar__wide-copy'))
      .not.toBeNull()

    wrapper.unmount()
  })
})
