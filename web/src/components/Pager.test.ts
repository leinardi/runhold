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


import { afterEach, describe, expect, it } from 'vitest'
import { h, nextTick, ref } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import Pager from './Pager.vue'
import { makeTestI18n } from '@/test/i18n'

// A stream list: rows, then the pager under them, as Activity draws it.
function mountStream(onLoadMore: () => void) {
  const loading = ref(false)
  const hasMore = ref(true)
  const wrapper = mount({
    render: () => h('div', [
      h('div', { id: 'row1', tabindex: '-1' }, 'first'),
      h('div', { id: 'row2', tabindex: '-1' }, 'last'),
      h(Pager, { mode: 'stream', loading: loading.value, hasMore: hasMore.value, to: 2, total: 4, onLoadMore }),
    ]),
  }, { global: { plugins: [makeTestI18n()] }, attachTo: document.body })

  return { wrapper, loading, hasMore }
}

async function settle() {
  await nextTick()
  await flushPromises()
}

describe('Pager, stream Load more', () => {
  afterEach(() => { document.body.innerHTML = '' })

  // QA-180: the button is replaced by the end marker once the last page is in.
  it('gives focus to the last row loaded when the last page has loaded', async () => {
    const { wrapper, loading, hasMore } = mountStream(() => {})
    const button = wrapper.get('.pg-load')
    ;(button.element as HTMLElement).focus()
    await button.trigger('click')
    loading.value = true
    await settle()
    ;(document.activeElement as HTMLElement | null)?.blur()

    loading.value = false
    hasMore.value = false
    await settle()

    expect(document.activeElement).toBe(document.getElementById('row2'))
    wrapper.unmount()
  })

  // Disabled while the page loads, the button lost focus; it takes it back while there is more.
  it('gives focus back to the button while there is more to load', async () => {
    const { wrapper, loading } = mountStream(() => {})
    const button = wrapper.get('.pg-load')
    ;(button.element as HTMLElement).focus()
    await button.trigger('click')
    loading.value = true
    await settle()
    ;(document.activeElement as HTMLElement | null)?.blur()

    loading.value = false
    await settle()

    expect(document.activeElement).toBe(wrapper.get('.pg-load').element)
    wrapper.unmount()
  })
})
