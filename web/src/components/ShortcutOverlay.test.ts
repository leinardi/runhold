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

import { describe, expect, it, beforeEach, afterEach, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { defineComponent, h, ref, nextTick } from 'vue'
import { AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogPortal, AlertDialogRoot, AlertDialogTitle } from 'reka-ui'
import { RotateCw } from '@lucide/vue'
import ShortcutOverlay from './ShortcutOverlay.vue'
import ConfirmDialog from './confirm/ConfirmDialog.vue'
import { makeTestI18n } from '@/test/i18n'
import { workloadActions } from '@/actions/actionDefs'
import { useShortcutContext, __resetShortcutContext } from '@/composables/useShortcutContext'
import { useListRowFocus } from '@/composables/useListRowFocus'

vi.mock('vue-router', () => ({ useRouter: () => ({ push: vi.fn() }) }))
vi.mock('@/composables/useToast', () => ({ useToast: () => ({ error: vi.fn(), success: vi.fn() }) }))

function mountOverlay() {
  return mount(ShortcutOverlay, {
    global: { plugins: [makeTestI18n()] },
    attachTo: document.body,
  })
}

async function openOverlay() {
  window.dispatchEvent(new KeyboardEvent('keydown', { key: '?' }))
  await nextTick()
}

describe('ShortcutOverlay', () => {
  beforeEach(() => {
    __resetShortcutContext()
  })

  afterEach(() => {
    document.body.innerHTML = ''
  })

  it('lists the always-available shortcuts when nothing is registered', async () => {
    const wrapper = mountOverlay()
    await openOverlay()

    const text = document.body.textContent ?? ''
    expect(text).toContain('Navigation')
    expect(text).toContain('Go to Workloads')
    // No search field registered here, so `/` opens the palette — the row says so rather than
    // promising a field that is not on screen.
    expect(text).not.toContain('Focus search')
    expect(text).toContain('Open command palette')

    // keyboard-shortcuts.md: the overlay lists what is available *here*. With no list and no
    // actions registered, advertising j/k or Logs would teach the operator a key that does nothing.
    expect(text).not.toContain('Next row')
    expect(text).not.toContain('Logs')

    wrapper.unmount()
  })

  it('adds the contextual groups for whatever the surface registered', async () => {
    const { registerListNav, registerActions, registerFullScreen, registerSearchInput } =
      useShortcutContext()

    registerListNav({ rows: ['a'], focusedId: ref<string | null>(null), open: vi.fn() })
    registerActions({ entityType: 'workload', defs: workloadActions, actions: { L: vi.fn(), X: vi.fn() } })
    registerFullScreen(vi.fn())
    registerSearchInput(() => document.createElement('input'))

    const wrapper = mountOverlay()
    await openOverlay()

    const text = document.body.textContent ?? ''
    expect(text).toContain('Focus search')
    expect(text).toContain('Next row')
    // No open label given: Enter keeps its default description.
    expect(text).toContain('Open the focused row')
    expect(text).toContain('Expand the panel to full screen')
    expect(text).toContain('Actions on the focused workload')
    expect(text).toContain('Logs')
    expect(text).toContain('Remove')

    // Registered actions only: Terminal was not offered here, so it is not listed.
    expect(text).not.toContain('Terminal')

    wrapper.unmount()
  })

  // QA-115: Enter is listed only where it does something, in the words of what it does.
  it('describes Enter by the surface\'s open label, and leaves it out when Enter does nothing', async () => {
    const label = ref<'open' | 'expand' | null>('expand')
    useShortcutContext().registerListNav({ rows: ['a'], focusedId: ref<string | null>(null), open: vi.fn(), openLabel: label })
    const wrapper = mountOverlay()

    await openOverlay()
    expect(document.body.textContent).toContain('Expand the focused row')
    expect(document.body.textContent).not.toContain('Open the focused row')
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await nextTick()

    label.value = null
    await openOverlay()
    const text = document.body.textContent ?? ''
    expect(text).toContain('Next row')
    expect(text).not.toContain('Expand the focused row')
    expect(text).not.toContain('Open the focused row')

    wrapper.unmount()
  })

  // QA-50: a list page's row letters are listed once a row is focused, and only then — before that
  // they act on nothing.
  it('lists a focused list row\'s letters', async () => {
    const list = mount(defineComponent({
      setup() {
        useListRowFocus({
          rows: ['api'],
          actions: {
            entityType: 'workload',
            defs: workloadActions,
            resolve: (id) => ({ target: { serviceId: id, name: id }, ctx: { isBlocked: false, isAdmin: true, rolloutState: null, replicasRunning: null }, path: `/workloads/${id}` }),
          },
        })
      },
      template: '<div/>',
    }), { attachTo: document.body, global: { plugins: [makeTestI18n()] } })
    const wrapper = mountOverlay()

    await openOverlay()
    expect(document.body.textContent).not.toContain('Actions on the focused workload')
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await nextTick()

    useShortcutContext().moveFocus(1)
    await nextTick()
    await openOverlay()

    const text = document.body.textContent ?? ''
    expect(text).toContain('Actions on the focused workload')
    for (const label of ['Logs', 'Terminal', 'Inspect', 'Restart', 'Remove']) expect(text).toContain(label)

    wrapper.unmount()
    list.unmount()
  })

  // Sampled before the overlay opens, so what it lists is what a key would have reached. With a
  // drawer or a confirmation already up, the page behind it answers nothing — advertising its rows
  // would be advertising keys that cannot fire.
  it('drops the contextual groups when another dialog already owns the keyboard', async () => {
    const { registerListNav, registerActions } = useShortcutContext()

    registerListNav({ rows: ['a'], focusedId: ref<string | null>(null), open: vi.fn() })
    registerActions({ entityType: 'workload', defs: workloadActions, actions: { L: vi.fn() } })

    const dialog = document.createElement('div')
    dialog.setAttribute('role', 'dialog')
    document.body.appendChild(dialog)

    const wrapper = mountOverlay()
    await openOverlay()

    const text = document.body.textContent ?? ''
    expect(text).toContain('Go to Workloads')
    expect(text).not.toContain('Next row')
    expect(text).not.toContain('Logs')

    wrapper.unmount()
  })
})

// QA-167, QA-168: the overlay is a dialog layer of its own, over whatever is already open.
describe('ShortcutOverlay as a dialog', () => {
  // The confirmation as a bare reka layer, mounted beside the overlay. Its open state follows what
  // the layer asks for, as a v-model would, so an Escape it takes really closes it.
  const mountConfirmation = () => {
    const confirmation = mount(AlertDialogRoot, {
    props: { open: true, 'onUpdate:open': (open: boolean) => { void confirmation.setProps({ open }) } },
    slots: {
      default: () => h(AlertDialogPortal, () => h(AlertDialogContent, { 'data-testid': 'confirmation' }, () => [
        h(AlertDialogTitle, () => 'Restart?'),
        h(AlertDialogDescription, () => 'It restarts.'),
        h(AlertDialogCancel, () => 'Cancel'),
      ])),
    },
    attachTo: document.body,
  })
    return confirmation
  }

  const overlay = () => document.querySelector('[role="dialog"][aria-label="Keyboard shortcuts"]')
  const pressEscape = () =>
    (document.activeElement ?? document.body).dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))

  beforeEach(() => __resetShortcutContext())
  afterEach(() => { document.body.innerHTML = '' })

  it('closes on Escape before the confirmation underneath does', async () => {
    const confirmation = mountConfirmation()
    const wrapper = mountOverlay()
    await flushPromises()
    await openOverlay()
    await flushPromises()
    expect(overlay()).not.toBeNull()

    pressEscape()
    await flushPromises()

    expect(overlay()).toBeNull()
    expect(document.querySelector('[data-testid="confirmation"]')).not.toBeNull()
    wrapper.unmount()
    confirmation.unmount()
  })

  it('takes focus, and gives it back to its opener on Escape', async () => {
    const opener = document.createElement('button')
    opener.textContent = 'Opener'
    document.body.appendChild(opener)
    const wrapper = mountOverlay()
    opener.focus()

    await openOverlay()
    await flushPromises()
    expect(overlay()?.contains(document.activeElement)).toBe(true)

    pressEscape()
    await flushPromises()

    expect(overlay()).toBeNull()
    expect(document.activeElement).toBe(opener)
    wrapper.unmount()
  })
})

// QA-167 with the console's own confirmation, which takes Escape at the window in the capture phase.
describe('ShortcutOverlay over a ConfirmDialog', () => {
  afterEach(() => { document.body.innerHTML = '' })

  it('takes the first Escape, and the confirmation stays open', async () => {
    // Mounted first, as the shell mounts it at startup: its teleport sits before the page's dialog.
    const wrapper = mountOverlay()
    const confirmation = mount(ConfirmDialog, {
      props: { open: true, kind: 'primary', icon: RotateCw, title: 'Restart web?', description: 'Restarts it.', confirmLabel: 'Restart' },
      global: { plugins: [makeTestI18n()] },
      attachTo: document.body,
    })
    await flushPromises()
    await new Promise((resolve) => setTimeout(resolve, 0))
    await openOverlay()
    await flushPromises()

    ;(document.activeElement ?? document.body).dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    await flushPromises()

    expect(document.querySelector('[role="dialog"][aria-label="Keyboard shortcuts"]')).toBeNull()
    expect(confirmation.emitted('cancel')).toBeUndefined()
    wrapper.unmount()
    confirmation.unmount()
  })
})
