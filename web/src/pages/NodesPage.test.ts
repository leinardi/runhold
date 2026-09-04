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
import { mount, flushPromises } from '@vue/test-utils'
import { ref, nextTick } from 'vue'
import NodesPage from './NodesPage.vue'
import { makeTestI18n } from '@/test/i18n'
import { useShortcutContext, __resetShortcutContext } from '@/composables/useShortcutContext'

const nodes = vi.hoisted(() => ({ items: [] as Record<string, unknown>[] }))

vi.mock('@tanstack/vue-query', () => ({
  useQuery: () => ({
    data: ref(nodes.items),
    isPending: ref(false),
    isError: ref(false),
  }),
}))

vi.mock('@/api/nodes', () => ({
  nodeKeys: { list: () => ['nodes', 'list'] },
  listNodes: vi.fn(),
}))

function node(nodeId: string, hostname: string) {
  return { nodeId, hostname, role: 'worker', agentStatus: 'online', addr: '10.0.0.1' }
}

// attach: shortcut registrations are located by where they sit in the document, so a page that is
// never inserted into one answers no keys.
function mountPage() {
  return mount(NodesPage, {
    attachTo: document.body,
    global: {
      stubs: { NodeCard: true, SkeletonCard: true, EmptyState: true, SearchInput: true },
      plugins: [makeTestI18n()],
    },
  })
}

// The page is a list, so it answers j/k (docs/features/ui/keyboard-shortcuts.md). Enter is not
// registered: a node card is a role="button" and opens itself.
describe('NodesPage keyboard list navigation', () => {
  beforeEach(() => {
    __resetShortcutContext()
    nodes.items = [node('node-a', 'alpha'), node('node-b', 'beta')]
  })

  it('walks the rendered cards', async () => {
    const wrapper = mountPage()
    await flushPromises()

    const { moveFocus } = useShortcutContext()

    expect(moveFocus(1)).toBe(true)
    await nextTick()
    await nextTick()
    expect(document.activeElement?.getAttribute('data-shortcut-row')).toBe('node-a')

    moveFocus(1)
    await nextTick()
    await nextTick()
    expect(document.activeElement?.getAttribute('data-shortcut-row')).toBe('node-b')

    wrapper.unmount()
  })

  // Every card stays reachable by Tab until the operator takes over with j/k — the cards were
  // already focusable controls, and taking that away would leave a keyboard-only operator unable to
  // reach cards 2..N at all.
  it('leaves every card in the tab order until a row is focused', async () => {
    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.findAll('[data-shortcut-row]').map((row) => row.attributes('tabindex')))
      .toEqual(['0', '0'])

    useShortcutContext().moveFocus(1)
    await nextTick()

    expect(wrapper.findAll('[data-shortcut-row]').map((row) => row.attributes('tabindex')))
      .toEqual(['0', '-1'])

    wrapper.unmount()
  })

  it('leaves Enter to the focused card', async () => {
    const wrapper = mountPage()
    await flushPromises()

    const { moveFocus, openFocused } = useShortcutContext()
    moveFocus(1)

    expect(openFocused()).toBe(false)

    wrapper.unmount()
  })
})
