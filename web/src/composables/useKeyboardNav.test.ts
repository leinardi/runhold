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

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { defineComponent, ref } from 'vue'
import { mount } from '@vue/test-utils'
import { workloadActions } from '@/actions/actionDefs'
import { useShortcutContext, __resetShortcutContext } from './useShortcutContext'
import { useListRowFocus } from './useListRowFocus'
import { makeTestI18n } from '@/test/i18n'

const mockPush = vi.fn()
const mockToggle = vi.fn()
const mockOpenPalette = vi.fn()

vi.mock('vue-router', () => ({
  useRouter: () => ({ push: mockPush }),
}))
vi.mock('@/composables/useSidebar', () => ({
  useSidebar: () => ({ toggle: mockToggle }),
}))
vi.mock('@/composables/useCommandPalette', () => ({
  useCommandPalette: () => ({ open: mockOpenPalette }),
}))
// A viewer: no chord may depend on the role.
vi.mock('@/composables/useSession', () => ({
  useSession: () => ({ isAdmin: ref(false), isSessionPending: ref(false) }),
}))

const mockToastError = vi.fn()
vi.mock('./useToast', () => ({
  useToast: () => ({ error: mockToastError, success: vi.fn() }),
}))

// A component that runs setup and renders nothing, which is all a composable under test needs.
function host(setup: () => void) {
  return defineComponent({ setup, template: '<div/>' })
}

function fireKey(opts: Partial<KeyboardEventInit>) {
  window.dispatchEvent(new KeyboardEvent('keydown', opts))
}

describe('useKeyboardNav / onKeyDown', () => {
  let wrapper: ReturnType<typeof mount>

  beforeEach(async () => {
    vi.clearAllMocks()
    __resetShortcutContext()
    const { useKeyboardNav } = await import('./useKeyboardNav')
    wrapper = mount(host(() => { useKeyboardNav() }), { attachTo: document.body })
  })

  afterEach(() => {
    wrapper.unmount()
  })

  it('Cmd+K opens the command palette', () => {
    fireKey({ key: 'k', metaKey: true })
    expect(mockOpenPalette).toHaveBeenCalledOnce()
  })

  it('Ctrl+K opens the command palette', () => {
    fireKey({ key: 'k', ctrlKey: true })
    expect(mockOpenPalette).toHaveBeenCalledOnce()
  })

  it('\\ toggles the sidebar', () => {
    fireKey({ key: '\\' })
    expect(mockToggle).toHaveBeenCalledOnce()
  })

  it('g then d navigates to /', async () => {
    fireKey({ key: 'g' })
    fireKey({ key: 'd' })
    expect(mockPush).toHaveBeenCalledWith('/')
  })

  // QA-109: the spec gives the second key one second (keyboard-shortcuts.md).
  it('lets the g chord expire after 1 s', () => {
    vi.useFakeTimers()
    try {
      fireKey({ key: 'g' })
      vi.advanceTimersByTime(999)
      fireKey({ key: 'w' })
      expect(mockPush).toHaveBeenCalledWith('/workloads')

      mockPush.mockClear()
      fireKey({ key: 'g' })
      vi.advanceTimersByTime(1000)
      fireKey({ key: 'w' })
      expect(mockPush).not.toHaveBeenCalled()
    } finally {
      vi.useRealTimers()
    }
  })

  it('g then w navigates to /workloads', () => {
    fireKey({ key: 'g' })
    fireKey({ key: 'w' })
    expect(mockPush).toHaveBeenCalledWith('/workloads')
  })

  it('g then c navigates to /containers', () => {
    fireKey({ key: 'g' })
    fireKey({ key: 'c' })
    expect(mockPush).toHaveBeenCalledWith('/containers')
  })

  it('g then n navigates to /nodes', () => {
    fireKey({ key: 'g' })
    fireKey({ key: 'n' })
    expect(mockPush).toHaveBeenCalledWith('/nodes')
  })

  it('g then r navigates to /resources/networks', () => {
    fireKey({ key: 'g' })
    fireKey({ key: 'r' })
    expect(mockPush).toHaveBeenCalledWith('/resources/networks')
  })

  it('g then a navigates to /activity', () => {
    fireKey({ key: 'g' })
    fireKey({ key: 'a' })
    expect(mockPush).toHaveBeenCalledWith('/activity')
  })

  // A viewer too: a viewer's Settings is Appearance alone (security.md), so g s never leads to a
  // refusal.
  it('g then s navigates to /settings', () => {
    fireKey({ key: 'g' })
    fireKey({ key: 's' })
    expect(mockPush).toHaveBeenCalledWith('/settings')
  })

  it('g then unknown key does not navigate', () => {
    fireKey({ key: 'g' })
    fireKey({ key: 'z' })
    expect(mockPush).not.toHaveBeenCalled()
  })

  it('ignores keys when input is focused', () => {
    const input = document.createElement('input')
    document.body.appendChild(input)
    input.focus()
    fireKey({ key: '\\' })
    expect(mockToggle).not.toHaveBeenCalled()
    input.remove()
  })

  it('ignores keys with modifier (altKey)', () => {
    fireKey({ key: 'g', altKey: true })
    fireKey({ key: 'd' })
    expect(mockPush).not.toHaveBeenCalled()
  })

  it('ignores keys with modifier (ctrlKey) unless Ctrl+K', () => {
    fireKey({ key: 'g', ctrlKey: true })
    fireKey({ key: 'd' })
    expect(mockPush).not.toHaveBeenCalled()
  })

  it('ignores keys while a terminal pane has focus', () => {
    // xterm.js keeps focus on a helper element inside .xterm; every keystroke there belongs to the
    // shell on the other end, so `x` must not open a removal preflight.
    const pane = document.createElement('div')
    pane.className = 'xterm'
    const helper = document.createElement('div')
    helper.tabIndex = 0
    pane.appendChild(helper)
    document.body.appendChild(pane)
    helper.focus()

    const remove = vi.fn()
    useShortcutContext().registerActions({ entityType: 'workload', defs: workloadActions, actions: { X: remove } })

    fireKey({ key: 'x' })
    expect(remove).not.toHaveBeenCalled()

    pane.remove()
  })

  it('/ focuses the registered search input', () => {
    const input = document.createElement('input')
    document.body.appendChild(input)
    useShortcutContext().registerSearchInput(() => input)

    fireKey({ key: '/' })

    expect(document.activeElement).toBe(input)
    expect(mockOpenPalette).not.toHaveBeenCalled()

    input.blur()
    input.remove()
  })

  it('/ opens the command palette when no search input is registered', () => {
    fireKey({ key: '/' })
    expect(mockOpenPalette).toHaveBeenCalledOnce()
  })

  it('j/k move the focused row and Enter opens it', () => {
    const focusedId = ref<string | null>(null)
    const open = vi.fn()
    useShortcutContext().registerListNav({ rows: ['a', 'b'], focusedId, open })

    fireKey({ key: 'j' })
    expect(focusedId.value).toBe('a')

    fireKey({ key: 'j' })
    expect(focusedId.value).toBe('b')

    fireKey({ key: 'k' })
    expect(focusedId.value).toBe('a')

    fireKey({ key: 'Enter' })
    expect(open).toHaveBeenCalledWith('a')
  })

  it('Escape leaves the focused row', () => {
    const focusedId = ref<string | null>('a')
    useShortcutContext().registerListNav({ rows: ['a'], focusedId, open: vi.fn() })

    fireKey({ key: 'Escape' })
    expect(focusedId.value).toBeNull()
  })

  it('letter keys run the registered actions, upper or lower case', () => {
    const logs = vi.fn()
    const remove = vi.fn()
    useShortcutContext().registerActions({ entityType: 'workload', defs: workloadActions, actions: { L: logs, X: remove } })

    fireKey({ key: 'l' })
    fireKey({ key: 'X', shiftKey: true })

    expect(logs).toHaveBeenCalledOnce()
    expect(remove).toHaveBeenCalledOnce()
  })

  // QA-50: on a list page the letters act on the row j/k landed on, from the keyboard itself.
  it('runs the focused row\'s letters, and answers a blocked one with its reason', async () => {
    const list = mount(
      host(() => {
        useListRowFocus({
            rows: ['a', 'b'],
            actions: {
              entityType: 'workload',
              defs: workloadActions,
              resolve: (id) => ({
                target: { serviceId: id, name: id },
                ctx: { isBlocked: false, isAdmin: false, rolloutState: null, replicasRunning: null },
                path: `/workloads/${id}`,
              }),
            },
          })
      }),
      { attachTo: document.body, global: { plugins: [makeTestI18n()] } },
    )

    fireKey({ key: 'l' })
    expect(mockPush).not.toHaveBeenCalled()

    fireKey({ key: 'j' })
    fireKey({ key: 'j' })
    await Promise.resolve()
    fireKey({ key: 'l' })
    expect(mockPush).toHaveBeenCalledExactlyOnceWith('/workloads/b?runtime=logs')

    fireKey({ key: 'r' })
    expect(mockToastError).toHaveBeenCalledExactlyOnceWith('Admin role required')
    expect(mockPush).toHaveBeenCalledOnce()

    list.unmount()
  })

  it('F toggles the registered panel', () => {
    const toggleFull = vi.fn()
    useShortcutContext().registerFullScreen(toggleFull)

    fireKey({ key: 'f' })
    expect(toggleFull).toHaveBeenCalledOnce()
  })

  it('g d still navigates rather than running the digest-refresh action', () => {
    const refresh = vi.fn()
    useShortcutContext().registerActions({ entityType: 'workload', defs: workloadActions, actions: { D: refresh } })

    fireKey({ key: 'g' })
    fireKey({ key: 'd' })

    expect(mockPush).toHaveBeenCalledWith('/')
    expect(refresh).not.toHaveBeenCalled()
  })

  it('leaves Enter to a focused button rather than opening the row', () => {
    const focusedId = ref<string | null>('a')
    const open = vi.fn()
    useShortcutContext().registerListNav({ rows: ['a'], focusedId, open })

    const button = document.createElement('button')
    document.body.appendChild(button)
    button.focus()

    const event = new KeyboardEvent('keydown', { key: 'Enter', cancelable: true })
    window.dispatchEvent(event)

    // Both halves matter: the row must not open, and the key must not be preventDefault()ed —
    // cancelling keydown is what would leave the button itself dead.
    expect(open).not.toHaveBeenCalled()
    expect(event.defaultPrevented).toBe(false)

    button.blur()
    button.remove()
  })

  it('opens the focused row on Enter when nothing else claims the key', () => {
    const focusedId = ref<string | null>('a')
    const open = vi.fn()
    useShortcutContext().registerListNav({ rows: ['a'], focusedId, open })

    fireKey({ key: 'Enter' })
    expect(open).toHaveBeenCalledWith('a')
  })

  it('does not stack the command palette on an open dialog when / is pressed', () => {
    const dialog = document.createElement('div')
    dialog.setAttribute('role', 'dialog')
    document.body.appendChild(dialog)

    fireKey({ key: '/' })

    expect(mockOpenPalette).not.toHaveBeenCalled()

    dialog.remove()
  })
})

// QA-167, QA-168: while a dialog is open, the global keys reach nothing behind it.
describe('useKeyboardNav with a dialog open', () => {
  let wrapper: ReturnType<typeof mount>
  let dialog: HTMLElement

  beforeEach(async () => {
    vi.clearAllMocks()
    __resetShortcutContext()
    const { useKeyboardNav } = await import('./useKeyboardNav')
    wrapper = mount(host(() => { useKeyboardNav() }), { attachTo: document.body })
    dialog = document.createElement('div')
    dialog.setAttribute('role', 'alertdialog')
    document.body.appendChild(dialog)
  })

  afterEach(() => {
    dialog.remove()
    wrapper.unmount()
  })

  it('Ctrl+K stacks no palette on the dialog, and still keeps the browser binding away', () => {
    const event = new KeyboardEvent('keydown', { key: 'k', ctrlKey: true, cancelable: true })
    window.dispatchEvent(event)

    expect(mockOpenPalette).not.toHaveBeenCalled()
    expect(event.defaultPrevented).toBe(true)
  })

  it('\\ leaves the sidebar alone', () => {
    fireKey({ key: '\\' })
    expect(mockToggle).not.toHaveBeenCalled()
  })

  it('g then a navigates nowhere', () => {
    fireKey({ key: 'g' })
    fireKey({ key: 'a' })
    expect(mockPush).not.toHaveBeenCalled()
  })

  it('a chord begun before the dialog opened navigates nowhere', () => {
    dialog.remove()
    fireKey({ key: 'g' })
    document.body.appendChild(dialog)
    fireKey({ key: 'w' })
    expect(mockPush).not.toHaveBeenCalled()
  })
})
