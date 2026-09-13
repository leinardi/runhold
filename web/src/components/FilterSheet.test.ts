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
import { flushPromises } from '@vue/test-utils'
import { h } from 'vue'
import FilterSheet from './FilterSheet.vue'
import { mountWithI18n } from '@/test/mount'
import { stubViewport } from '@/test/viewport'

function mountSheet(activeCount = 0) {
  return mountWithI18n(FilterSheet, {
    props: { label: 'Workload filters', activeCount },
    slots: { default: () => h('button', { class: 'chip' }, 'Needs attention') },
    attach: true,
  })
}

describe('FilterSheet', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  // On a wide viewport it is not a component the operator can see at all — the chips render exactly
  // where the page put them.
  it('renders the chips inline on a wide viewport', () => {
    stubViewport(false)

    const wrapper = mountSheet()

    expect(wrapper.text()).toContain('Needs attention')
    expect(wrapper.text()).not.toContain('Filters')

    wrapper.unmount()
  })

  it('collapses the chips behind a Filters button on a phone', async () => {
    stubViewport(true)

    const wrapper = mountSheet()
    await flushPromises()

    expect(wrapper.text()).toContain('Filters')
    expect(wrapper.text()).not.toContain('Needs attention')

    await wrapper.get('.filtersheet__trigger').trigger('click')
    await flushPromises()

    // The sheet is portalled to the body.
    expect(document.body.textContent).toContain('Needs attention')

    wrapper.unmount()
  })

  // A collapsed filter set that says nothing about itself is how an operator ends up staring at a
  // filtered list wondering where the rest of it went.
  it('says how many filters are narrowing the list', async () => {
    stubViewport(true)

    const wrapper = mountSheet(2)
    await flushPromises()

    expect(wrapper.get('.filtersheet__trigger').text()).toContain('Filters (2)')

    wrapper.unmount()
  })

  it('closes on Done, having filtered as each chip was tapped', async () => {
    stubViewport(true)

    const wrapper = mountSheet(1)
    await flushPromises()

    await wrapper.get('.filtersheet__trigger').trigger('click')
    await flushPromises()

    const done = [...document.querySelectorAll('button')]
      .find((button) => button.textContent?.trim() === 'Done')
    expect(done).toBeTruthy()

    done!.click()
    await flushPromises()

    expect(document.body.textContent).not.toContain('Needs attention')

    wrapper.unmount()
  })

  // A sheet holding one chip that clears the filter it names ends the interaction when tapped. The
  // caller's own v-if would otherwise unmount the dialog while it is open, rather than closing it.
  it('closes on a selection when the caller says its chips end the interaction', async () => {
    stubViewport(true)

    const wrapper = mountWithI18n(FilterSheet, {
      props: { label: 'Activity filters', activeCount: 1, closeOnSelect: true },
      slots: { default: () => h('button', { class: 'chip' }, 'Run 4f2a') },
      attach: true,
    })
    await flushPromises()

    await wrapper.get('.filtersheet__trigger').trigger('click')
    await flushPromises()

    const chip = [...document.querySelectorAll<HTMLElement>('.filtersheet__body .chip')][0]
    chip!.click()
    await flushPromises()

    expect(document.querySelector('.filtersheet__body')).toBeNull()

    wrapper.unmount()
  })

  // The default: tapping a chip narrows the list and the operator stays in the sheet to tap another.
  it('stays open on a selection otherwise', async () => {
    stubViewport(true)

    const wrapper = mountSheet(1)
    await flushPromises()

    await wrapper.get('.filtersheet__trigger').trigger('click')
    await flushPromises()

    const chip = document.querySelector<HTMLElement>('.filtersheet__body .chip')
    chip!.click()
    await flushPromises()

    expect(document.querySelector('.filtersheet__body')).not.toBeNull()

    wrapper.unmount()
  })
})
