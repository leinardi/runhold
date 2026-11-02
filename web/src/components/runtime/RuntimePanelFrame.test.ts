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
import { nextTick } from 'vue'
import { Box } from '@lucide/vue'
import RuntimePanelFrame from './RuntimePanelFrame.vue'
import { mountWithI18n } from '@/test/mount'
import { stubViewport } from '@/test/viewport'
import { containerActions } from '@/actions/actionDefs'
import { useShortcutContext, __resetShortcutContext } from '@/composables/useShortcutContext'

function workspaceOf(height: number): HTMLElement {
  const el = document.createElement('div')
  el.getBoundingClientRect = () => ({ height } as DOMRect)
  document.body.appendChild(el)

  return el
}

function mountFrame(height = 900) {
  return mountWithI18n(RuntimePanelFrame, {
    props: { title: 'api', subtitle: 'registry.example/api:1', leadIcon: Box, workspace: workspaceOf(height) },
    slots: { default: '<input class="body-input" />' },
    attach: true,
  })
}

function section(): HTMLElement {
  return document.querySelector<HTMLElement>('section.rpanel')!
}

function fullToggle(): HTMLButtonElement {
  return document.querySelector<HTMLButtonElement>('.runtime-icon-btn--full')!
}

function esc(): KeyboardEvent {
  const event = new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true })
  document.body.dispatchEvent(event)

  return event
}

describe('RuntimePanelFrame', () => {
  beforeEach(() => {
    __resetShortcutContext()
    document.body.innerHTML = ''
    stubViewport(false)
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('is a non-modal complementary region that takes focus when it opens', () => {
    mountFrame()

    const el = section()
    expect(el.getAttribute('role')).toBe('complementary')
    expect(el.hasAttribute('aria-modal')).toBe(false)
    expect(el.getAttribute('aria-label')).toBe('api runtime panel')
    expect(el.hasAttribute('data-runtime-panel')).toBe(true)
    expect(document.activeElement).toBe(el)
  })

  it('docks with a resize handle when the workspace has room for a split (440px)', () => {
    mountFrame(440)

    expect(section().classList.contains('full')).toBe(false)
    expect(section().style.height).toBe('200px')
    const handle = document.querySelector('.rp-handle')!
    expect(handle.getAttribute('role')).toBe('separator')
    expect(handle.getAttribute('aria-valuemin')).toBe('200')
    expect(handle.getAttribute('aria-valuemax')).toBe('200')
    expect(document.querySelector('.dh-note')).toBeNull()
    expect(fullToggle().hasAttribute('aria-disabled')).toBe(false)
  })

  it('goes full screen when the workspace is one pixel short of a split (439px)', () => {
    mountFrame(439)

    expect(section().classList.contains('full')).toBe(true)
    expect(document.querySelector('.rp-handle')).toBeNull()

    const note = document.querySelector('.dh-note')!
    expect(note.textContent).toContain('window too short to split')
    expect(note.querySelector('.sr-only')!.textContent).toContain('440px')

    const toggle = fullToggle()
    expect(toggle.disabled).toBe(false)
    expect(toggle.getAttribute('aria-disabled')).toBe('true')
    expect(toggle.getAttribute('aria-describedby')).toBe(note.id)
    expect(toggle.classList.contains('has-tip')).toBe(true)
  })

  it('goes full screen on a compact viewport and says why', () => {
    stubViewport(true)
    mountFrame(900)

    expect(section().classList.contains('full')).toBe(true)
    expect(document.querySelector('.dh-note')!.textContent).toContain('small screen')
  })

  // QA-101: the header is one row of three parts, the classes runtime-panel.css drops or truncates
  // by width: the identity (which truncates), then the controls, which end with Close. The note the
  // narrowest panel hides stays the full-screen toggle's description, which a hidden element can
  // still give.
  it('keeps Close as the last control of the one header row on a phone', () => {
    stubViewport(true)
    mountFrame(900)

    const header = document.querySelector('.runtime-header')!
    const parts = ['runtime-header__icon', 'runtime-header__copy', 'runtime-header__actions']
    expect([...header.children].map((el) => parts.find((part) => el.classList.contains(part)))).toEqual(parts)
    const controls = header.querySelector('.runtime-header__actions')!
    expect(controls.lastElementChild!.getAttribute('aria-label')).toBe('Close panel')
    expect(fullToggle().getAttribute('aria-describedby')).toBe(controls.querySelector('.dh-note')!.id)
  })

  it('toggles a chosen full screen from the button and from F', async () => {
    mountFrame()
    const shortcuts = useShortcutContext()

    fullToggle().click()
    await nextTick()
    expect(section().classList.contains('full')).toBe(true)
    expect(fullToggle().getAttribute('aria-pressed')).toBe('true')

    expect(shortcuts.toggleFullScreen()).toBe(true)
    await nextTick()
    expect(section().classList.contains('full')).toBe(false)
  })

  it('leaves a forced full screen alone on click and on F', async () => {
    const wrapper = mountFrame(439)
    const shortcuts = useShortcutContext()

    fullToggle().click()
    shortcuts.toggleFullScreen()
    await nextTick()

    expect(section().classList.contains('full')).toBe(true)
    expect(wrapper.emitted('close')).toBeUndefined()
  })

  it('leaves a chosen full screen on the first Esc and closes on the second', async () => {
    const wrapper = mountFrame()

    fullToggle().click()
    await nextTick()

    const first = esc()
    await nextTick()
    expect(first.defaultPrevented).toBe(true)
    expect(section().classList.contains('full')).toBe(false)
    expect(wrapper.emitted('close')).toBeUndefined()

    esc()
    expect(wrapper.emitted('close')).toHaveLength(1)
  })

  it('closes at once on Esc while the full screen is forced', () => {
    const wrapper = mountFrame(439)

    esc()
    expect(wrapper.emitted('close')).toHaveLength(1)
  })

  it('leaves Esc to a field being typed in', () => {
    const wrapper = mountFrame()
    document.querySelector<HTMLInputElement>('.body-input')!.focus()

    const event = esc()
    expect(event.defaultPrevented).toBe(false)
    expect(wrapper.emitted('close')).toBeUndefined()
  })

  it('leaves Esc to an open dialog', () => {
    const wrapper = mountFrame()
    const dialog = document.createElement('div')
    dialog.setAttribute('role', 'alertdialog')
    document.body.appendChild(dialog)

    const event = esc()
    expect(event.defaultPrevented).toBe(false)
    expect(wrapper.emitted('close')).toBeUndefined()
  })

  it('closes from the close button and stops listening once unmounted', () => {
    const wrapper = mountFrame()

    document.querySelector<HTMLButtonElement>('[aria-label="Close panel"]')!.click()
    expect(wrapper.emitted('close')).toHaveLength(1)

    wrapper.unmount()
    const event = esc()
    expect(event.defaultPrevented).toBe(false)
  })

  it('registers the tab letters for as long as it is mounted', () => {
    const run = vi.fn()
    const wrapper = mountWithI18n(RuntimePanelFrame, {
      props: { title: 'api', leadIcon: Box, workspace: workspaceOf(900), shortcutActions: { entityType: 'container', defs: containerActions, actions: { L: run } } },
      attach: true,
    })
    const shortcuts = useShortcutContext()

    expect(shortcuts.runAction('L')).toBe(true)
    expect(run).toHaveBeenCalledOnce()

    wrapper.unmount()
    expect(shortcuts.runAction('L')).toBe(false)
  })
})
