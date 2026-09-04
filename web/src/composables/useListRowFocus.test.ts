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

import { describe, it, expect, vi, beforeEach } from 'vitest'
import { defineComponent, nextTick } from 'vue'
import { mount } from '@vue/test-utils'
import { useListRowFocus, SHORTCUT_ROW_ATTR } from './useListRowFocus'
import { useShortcutContext, __resetShortcutContext } from './useShortcutContext'

// A list page in miniature: rows carrying the attribute the composable focuses by, with the roving
// tabindex it hands back.
const ListPage = defineComponent({
  props: {
    ids: { type: Array as () => string[], required: true },
    open: { type: Function as unknown as () => (id: string) => void, default: undefined },
    singleTabStop: { type: Boolean, default: false },
  },
  setup(props) {
    const { focusedId, rowTabIndex } = useListRowFocus({
      rows: () => props.ids,
      open: props.open,
      singleTabStop: props.singleTabStop,
    })

    return { focusedId, rowTabIndex, SHORTCUT_ROW_ATTR }
  },
  template: `
    <div>
      <article
        v-for="id in ids"
        :key="id"
        v-bind="{ [SHORTCUT_ROW_ATTR]: id }"
        :tabindex="rowTabIndex(id)"
      >{{ id }}</article>
    </div>
  `,
})

function mountList(ids: string[], open?: (id: string) => void) {
  return mount(ListPage, { props: { ids, open }, attachTo: document.body })
}

describe('useListRowFocus', () => {
  beforeEach(() => {
    __resetShortcutContext()
  })

  it('moves real DOM focus onto the row j/k lands on', async () => {
    const wrapper = mountList(['a', 'b'])
    const { moveFocus } = useShortcutContext()

    moveFocus(1)
    await nextTick()
    await nextTick()

    // Focus itself, not a page-local highlight: it is what shows the row's own --ring, what a screen
    // reader announces, and what leaves Enter with the row's existing handler.
    expect(document.activeElement?.getAttribute(SHORTCUT_ROW_ATTR)).toBe('a')

    moveFocus(1)
    await nextTick()
    await nextTick()

    expect(document.activeElement?.getAttribute(SHORTCUT_ROW_ATTR)).toBe('b')

    wrapper.unmount()
  })

  // A list of rows that were already focusable keeps every one of them reachable by Tab until the
  // operator takes over with j/k. Collapsing it to one stop would take cards 2..N away from a
  // keyboard-only operator, who has no arrow key to get them back.
  it('leaves an ordinary list alone until a row is focused', async () => {
    const wrapper = mountList(['a', 'b', 'c'])

    expect(wrapper.findAll('article').map((row) => row.attributes('tabindex')))
      .toEqual(['0', '0', '0'])

    const { moveFocus, clearFocus } = useShortcutContext()
    moveFocus(1)
    moveFocus(1)
    await nextTick()

    // With a row focused, Tab leaves the list from there rather than walking the rest of it.
    expect(wrapper.findAll('article').map((row) => row.attributes('tabindex')))
      .toEqual(['-1', '0', '-1'])

    clearFocus()
    await nextTick()

    expect(wrapper.findAll('article').map((row) => row.attributes('tabindex')))
      .toEqual(['0', '0', '0'])

    wrapper.unmount()
  })

  // A table of rows that were not focusable before must not become one tab stop per row on the
  // console's densest surfaces.
  it('keeps a single tab stop for a list that asks for one', async () => {
    const wrapper = mount(ListPage, {
      props: { ids: ['a', 'b', 'c'], singleTabStop: true },
      attachTo: document.body,
    })

    expect(wrapper.findAll('article').map((row) => row.attributes('tabindex')))
      .toEqual(['0', '-1', '-1'])

    useShortcutContext().moveFocus(-1)
    await nextTick()

    expect(wrapper.findAll('article').map((row) => row.attributes('tabindex')))
      .toEqual(['-1', '-1', '0'])

    wrapper.unmount()
  })

  // A focused row that a filter removes would otherwise leave every rendered row at -1: the list
  // would be unreachable by Tab, and Esc could not rescue it from inside the search field that
  // caused it.
  it('gives the tab stop back when the focused row is filtered away', async () => {
    const wrapper = mount(ListPage, {
      props: { ids: ['a', 'b'], singleTabStop: true },
      attachTo: document.body,
    })

    useShortcutContext().moveFocus(1)
    await nextTick()

    await wrapper.setProps({ ids: ['b'] })

    expect(wrapper.findAll('article').map((row) => row.attributes('tabindex'))).toEqual(['0'])

    wrapper.unmount()
  })

  it('gives up focus on Esc so the next Tab starts from the top of the page', async () => {
    const wrapper = mountList(['a'])
    const { moveFocus, clearFocus } = useShortcutContext()

    moveFocus(1)
    await nextTick()
    await nextTick()

    expect(document.activeElement?.getAttribute(SHORTCUT_ROW_ATTR)).toBe('a')

    clearFocus()
    await nextTick()

    expect(document.activeElement?.getAttribute(SHORTCUT_ROW_ATTR) ?? null).toBeNull()

    wrapper.unmount()
  })

  it('opens the focused row when the list has somewhere to go', () => {
    const open = vi.fn()
    const wrapper = mountList(['a', 'b'], open)
    const { moveFocus, openFocused } = useShortcutContext()

    moveFocus(1)

    expect(openFocused()).toBe(true)
    expect(open).toHaveBeenCalledWith('a')

    wrapper.unmount()
  })

  // A resource table has no detail view. Enter there must stay with the browser rather than being
  // swallowed by a handler with nothing to do.
  it('leaves Enter alone when the list opens nothing', () => {
    const wrapper = mountList(['a'])
    const { moveFocus, openFocused } = useShortcutContext()

    moveFocus(1)

    expect(openFocused()).toBe(false)

    wrapper.unmount()
  })

  it('stops answering once the list is gone', () => {
    const wrapper = mountList(['a'])
    const { moveFocus } = useShortcutContext()

    wrapper.unmount()

    expect(moveFocus(1)).toBe(false)
  })

  it('walks the rows that are on screen now, not the ones there at mount', async () => {
    const wrapper = mountList(['a', 'b', 'c'])
    const { moveFocus } = useShortcutContext()

    moveFocus(1)
    await nextTick()

    await wrapper.setProps({ ids: ['x', 'y'] })

    moveFocus(1)
    await nextTick()
    await nextTick()

    // 'a' is no longer rendered; the next move lands on the current list.
    expect(document.activeElement?.getAttribute(SHORTCUT_ROW_ATTR)).toBe('x')

    wrapper.unmount()
  })
})
