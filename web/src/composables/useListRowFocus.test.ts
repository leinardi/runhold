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
import { workloadActions, type WorkloadActionCtx, type WorkloadActionTarget } from '@/actions/actionDefs'
import type { RowActions } from './useRowShortcuts'
import { makeTestI18n } from '@/test/i18n'

const rowActionMocks = vi.hoisted(() => ({ push: vi.fn(), toastError: vi.fn() }))

vi.mock('vue-router', () => ({ useRouter: () => ({ push: rowActionMocks.push }) }))

vi.mock('./useToast', () => ({ useToast: () => ({ error: rowActionMocks.toastError, success: vi.fn() }) }))

// A list page in miniature: rows carrying the attribute the composable focuses by, with the roving
// tabindex it hands back.
const ListPage = defineComponent({
  props: {
    ids: { type: Array as () => string[], required: true },
    open: { type: Function as unknown as () => (id: string) => void, default: undefined },
    singleTabStop: { type: Boolean, default: false },
    actions: { type: Object as () => RowActions<WorkloadActionTarget, WorkloadActionCtx>, default: undefined },
  },
  setup(props) {
    const { focusedId, rowTabIndex } = useListRowFocus({
      rows: () => props.ids,
      open: props.open,
      singleTabStop: props.singleTabStop,
      actions: props.actions,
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

// QA-50: the row context of keyboard-shortcuts.md. A row focused with j/k answers L/T/I/R/X the way
// its detail page does, from the same catalog defs.
describe('useListRowFocus row actions', () => {
  function workloadRows(blocked: boolean): RowActions<WorkloadActionTarget, WorkloadActionCtx> {
    return {
      entityType: 'workload',
      defs: workloadActions,
      resolve: (id) => ({
        target: { serviceId: id, name: id },
        ctx: { isBlocked: blocked, isAdmin: true, rolloutState: null, replicasRunning: null },
        path: `/workloads/${id}`,
      }),
    }
  }

  function mountActions(blocked = false) {
    return mount(ListPage, {
      props: { ids: ['api', 'web'], actions: workloadRows(blocked) },
      attachTo: document.body,
      global: { plugins: [makeTestI18n()] },
    })
  }

  beforeEach(() => {
    __resetShortcutContext()
    rowActionMocks.push.mockClear()
    rowActionMocks.toastError.mockClear()
  })

  it('binds no letter until a row is focused', () => {
    const wrapper = mountActions()

    expect(useShortcutContext().activeContext().actionKeys).toEqual([])
    expect(useShortcutContext().runAction('L')).toBe(false)

    wrapper.unmount()
  })

  // Each letter goes where the palette's command for it goes: the detail page, with the panel or the
  // confirmation open. R and X never act on a keystroke alone.
  it('binds the focused row\'s letters to its detail page, as the palette routes them', async () => {
    const wrapper = mountActions()
    const shortcuts = useShortcutContext()

    shortcuts.moveFocus(1)
    shortcuts.moveFocus(1)
    await nextTick()

    expect(shortcuts.activeContext()).toMatchObject({ entityType: 'workload', actionKeys: ['L', 'T', 'I', 'R', 'X'] })

    shortcuts.runAction('L')
    shortcuts.runAction('R')
    shortcuts.runAction('X')

    expect(rowActionMocks.push.mock.calls).toEqual([
      ['/workloads/web?runtime=logs'],
      ['/workloads/web?confirm=restart'],
      ['/workloads/web?confirm=remove'],
    ])

    wrapper.unmount()
  })

  // The row moves with j/k, so a letter that came and went with each row would read as a key that
  // sometimes does nothing. A blocked one stays bound and says why.
  it('answers a blocked letter with the gate\'s reason and goes nowhere', async () => {
    const wrapper = mountActions(true)
    const shortcuts = useShortcutContext()

    shortcuts.moveFocus(1)
    await nextTick()
    shortcuts.runAction('R')

    expect(rowActionMocks.toastError).toHaveBeenCalledExactlyOnceWith('Agent offline — action unavailable')
    expect(rowActionMocks.push).not.toHaveBeenCalled()

    // Inspect has no gate here and still opens.
    shortcuts.runAction('I')
    expect(rowActionMocks.push).toHaveBeenCalledExactlyOnceWith('/workloads/api?runtime=inspect')

    wrapper.unmount()
  })
})
