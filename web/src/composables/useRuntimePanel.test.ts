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

import { beforeEach, describe, expect, it } from 'vitest'
import {
  RUNTIME_PANEL_ATTR,
  __resetRuntimePanel,
  closeRuntimePanel,
  isRuntimePanelOpen,
  keepRuntimePanelFocus,
  openRuntimePanel,
  registerRuntimePanelFallback,
  runtimePanelSeq,
  runtimePanelTarget,
} from './useRuntimePanel'
import type { RuntimePanelTarget } from '@/lib/runtimePanelTarget'

function target(targetId = 'ctr-1'): RuntimePanelTarget {
  return { kind: 'runtime', targetType: 'container', targetId, title: targetId, tab: 'logs' }
}

function button(parent: HTMLElement = document.body): HTMLButtonElement {
  const el = document.createElement('button')
  parent.appendChild(el)

  return el
}

// The panel's section, as the frame renders it: a control inside it is about to vanish with it.
function panelSection(): HTMLElement {
  const section = document.createElement('section')
  section.setAttribute(RUNTIME_PANEL_ATTR, '')
  document.body.appendChild(section)

  return section
}

describe('useRuntimePanel', () => {
  let main: HTMLElement

  beforeEach(() => {
    __resetRuntimePanel()
    document.body.innerHTML = ''
    main = document.createElement('main')
    main.tabIndex = -1
    document.body.appendChild(main)
    registerRuntimePanelFallback(() => main)
  })

  it('opens on a target and returns focus to the opener on close', () => {
    const opener = button()

    openRuntimePanel(target(), opener)
    expect(isRuntimePanelOpen.value).toBe(true)
    expect(runtimePanelTarget.value).toEqual(target())

    closeRuntimePanel()
    expect(isRuntimePanelOpen.value).toBe(false)
    expect(document.activeElement).toBe(opener)
  })

  it('uses the focused element as the opener when none is given', () => {
    const opener = button()
    opener.focus()

    openRuntimePanel(target())
    main.focus()
    closeRuntimePanel()

    expect(document.activeElement).toBe(opener)
  })

  it('takes a new return target from a page button that replaces the target', () => {
    const first = button()
    const second = button()

    openRuntimePanel(target('ctr-1'), first)
    openRuntimePanel(target('ctr-2'), second)
    expect(runtimePanelTarget.value).toEqual(target('ctr-2'))

    closeRuntimePanel()
    expect(document.activeElement).toBe(second)
  })

  it('keeps the original return target when the replacement comes from inside the panel', () => {
    const opener = button()
    const inside = button(panelSection())

    openRuntimePanel(target('ctr-1'), opener)
    openRuntimePanel(target('ctr-2'), inside)
    closeRuntimePanel()

    expect(document.activeElement).toBe(opener)
  })

  it.each(['dialog', 'alertdialog'])('ignores an opener inside a %s, such as the palette', (role) => {
    const overlay = document.createElement('div')
    overlay.setAttribute('role', role)
    document.body.appendChild(overlay)

    // Fresh open: there is nothing to keep, so focus goes to the page.
    openRuntimePanel(target(), button(overlay))
    closeRuntimePanel()
    expect(document.activeElement).toBe(main)

    // Replacement: the page opener it already had survives.
    const opener = button()
    openRuntimePanel(target('ctr-1'), opener)
    openRuntimePanel(target('ctr-2'), button(overlay))
    closeRuntimePanel()
    expect(document.activeElement).toBe(opener)
  })

  // The item goes with its menu; the trigger that labels the menu is still there once it has closed.
  it('returns focus to the trigger of the menu an item opened the panel from', () => {
    const trigger = button()
    trigger.id = 'more-trigger'
    const menu = document.createElement('div')
    menu.setAttribute('role', 'menu')
    menu.setAttribute('aria-labelledby', 'more-trigger')
    document.body.appendChild(menu)
    const item = button(menu)

    openRuntimePanel(target(), item)
    menu.remove()
    closeRuntimePanel()

    expect(document.activeElement).toBe(trigger)
  })

  it('keeps an overlay from pulling focus back out of the panel it just opened', () => {
    const section = panelSection()
    const inside = button(section)
    inside.focus()

    const intoPanel = new Event('focus.autoFocusOnUnmount', { cancelable: true })
    keepRuntimePanelFocus(intoPanel)
    expect(intoPanel.defaultPrevented).toBe(true)

    // Any other close gives focus back to the overlay's trigger as usual.
    button().focus()
    const elsewhere = new Event('focus.autoFocusOnUnmount', { cancelable: true })
    keepRuntimePanelFocus(elsewhere)
    expect(elsewhere.defaultPrevented).toBe(false)
  })

  it('falls back to the page when the opener has left the document', () => {
    const opener = button()

    openRuntimePanel(target(), opener)
    opener.remove()
    closeRuntimePanel()

    expect(document.activeElement).toBe(main)
  })

  it('counts every open, the same target twice included', () => {
    expect(runtimePanelSeq.value).toBe(0)

    openRuntimePanel(target())
    openRuntimePanel(target())
    expect(runtimePanelSeq.value).toBe(2)

    closeRuntimePanel()
    openRuntimePanel(target('ctr-2'))
    expect(runtimePanelSeq.value).toBe(3)
  })

  it('does nothing when closed twice', () => {
    const opener = button()
    openRuntimePanel(target(), opener)
    closeRuntimePanel()

    main.focus()
    closeRuntimePanel()

    expect(document.activeElement).toBe(main)
  })
})
