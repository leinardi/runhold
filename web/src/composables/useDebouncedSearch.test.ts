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

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, nextTick, ref, type Ref } from 'vue'
import { mount } from '@vue/test-utils'
import { useDebouncedSearch } from './useDebouncedSearch'

function follow(initial: string): { box: Ref<string>; debounced: Ref<string>; unmount: () => void } {
  const box = ref(initial)
  const followed: { debounced?: Ref<string> } = {}
  const wrapper = mount(defineComponent({
    setup() {
      followed.debounced = useDebouncedSearch(box)
    },
    template: '<div/>',
  }))

  return { box, debounced: followed.debounced!, unmount: () => wrapper.unmount() }
}

describe('useDebouncedSearch', () => {
  beforeEach(() => {
    vi.useFakeTimers()
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  // A search restored from the URL is in effect from the first request.
  it('starts at the box\'s trimmed value', () => {
    const { debounced } = follow('  traefik ')

    expect(debounced.value).toBe('traefik')
  })

  it('follows typing once it pauses, with the last value', async () => {
    const { box, debounced } = follow('')

    box.value = 't'
    await nextTick()
    vi.advanceTimersByTime(100)
    box.value = 'tra '
    await nextTick()
    vi.advanceTimersByTime(249)

    expect(debounced.value).toBe('')

    vi.advanceTimersByTime(1)

    expect(debounced.value).toBe('tra')
  })

  // Clearing is not typing: the list should stop answering a search nobody is making.
  it('applies an emptied box at once, and drops a pending value', async () => {
    const { box, debounced } = follow('old')

    box.value = 'olde'
    await nextTick()
    box.value = '  '
    await nextTick()

    expect(debounced.value).toBe('')

    vi.advanceTimersByTime(1000)

    expect(debounced.value).toBe('')
  })

  it('drops a pending value when its owner unmounts', async () => {
    const { box, debounced, unmount } = follow('')

    box.value = 'late'
    await nextTick()
    unmount()
    vi.advanceTimersByTime(1000)

    expect(debounced.value).toBe('')
  })
})
