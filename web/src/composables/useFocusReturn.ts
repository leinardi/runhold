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

import { nextTick } from 'vue'

/** A place focus may go: an element, nothing, or a function asked only when it is needed. */
export type FocusCandidate = Element | null | undefined | (() => Element | null | undefined)

// What takes focus without a tabindex of its own.
const NATIVELY_FOCUSABLE = 'a[href], button, input, select, textarea, summary, [contenteditable="true"]'

// A list's rows, whichever way the list draws them.
const ROW = 'tr, [role="row"], [role="listitem"], [data-shortcut-row]'

function isRendered(el: Element): boolean {
  for (let node: Element | null = el; node; node = node.parentElement) {
    if (node instanceof HTMLElement && node.hidden) return false
    const style = getComputedStyle(node)
    if (style.display === 'none' || style.visibility === 'hidden') return false
  }

  return true
}

/**
 * Whether focus can land on `el` and mean something: still in the document, focusable at all, not
 * disabled, not aria-disabled, not inside an inert subtree, and rendered. Focus sent anywhere else
 * is dropped by the browser on `body`.
 */
export function isFocusable(el: Element | null | undefined): el is HTMLElement {
  if (!(el instanceof HTMLElement) || !el.isConnected) return false
  if (!el.matches(NATIVELY_FOCUSABLE) && !el.hasAttribute('tabindex')) return false
  if (el.matches(':disabled') || el.closest('[aria-disabled="true"]') !== null) return false
  if (el.closest('[inert]') !== null) return false

  return isRendered(el)
}

/** The page's own heading, else its main landmark: where focus goes when nothing named is left. */
function pageLandmark(): HTMLElement | null {
  const main = document.querySelector<HTMLElement>('main')
  return main?.querySelector<HTMLElement>('h1') ?? main
}

// A heading or a landmark is a destination, not a control: it takes focus by script only.
function asDestination(el: HTMLElement): HTMLElement | null {
  if (!el.isConnected || !el.matches('h1, h2, h3, main') || !isRendered(el)) return null
  if (!el.hasAttribute('tabindex')) el.setAttribute('tabindex', '-1')

  return el
}

function resolve(candidate: FocusCandidate): HTMLElement | null {
  const el = typeof candidate === 'function' ? candidate() : candidate
  if (isFocusable(el)) return el

  return el instanceof HTMLElement ? asDestination(el) : null
}

/**
 * Focuses the first candidate that can take focus, then the page's heading or main landmark, and
 * returns what it focused. Never `body`: an operator on a keyboard who lands there has to tab
 * from the top of the page to get back.
 */
export function focusFirst(...candidates: FocusCandidate[]): HTMLElement | null {
  for (const candidate of [...candidates, pageLandmark]) {
    const el = resolve(candidate)
    if (el) {
      // No jump when the target is already in view; scrolled the least way when it is not, since a
      // keyboard user cannot see focus off screen (QA-206).
      el.focus({ preventScroll: true })
      revealIfHidden(el)
      return el
    }
  }

  return null
}

function revealIfHidden(el: HTMLElement): void {
  const rect = el.getBoundingClientRect()
  const outside = rect.bottom > window.innerHeight || rect.top < 0
  if (outside && typeof el.scrollIntoView === 'function') el.scrollIntoView({ block: 'nearest' })
}

// What sticks to the top of the page, over the content that scrolls beneath it.
const STICKY = '.topbar, .detail-band'

/**
 * Brings a focused control of the page into view when it is off screen or under the sticky bars.
 * Centred rather than nearest: the nearest edge is the one the bars cover.
 */
export function revealInPage(el: HTMLElement): void {
  if (el.closest(STICKY)) return

  const rect = el.getBoundingClientRect()
  const covered = [...document.querySelectorAll(STICKY)].map((bar) => bar.getBoundingClientRect().bottom)
  const outside = rect.bottom > window.innerHeight || rect.top < Math.max(0, ...covered)
  if (outside && typeof el.scrollIntoView === 'function') el.scrollIntoView({ block: 'center' })
}

/** Whether focus has been lost: on `body`, or on an element that can no longer hold it. */
export function isFocusLost(): boolean {
  const active = document.activeElement
  return !active || active === document.body || !isFocusable(active)
}

/**
 * Runs `work`, then gives focus to the first candidate that can take it if the work lost it: the
 * control the operator pressed was disabled while it ran, or removed or replaced by its result. Focus
 * left on the page's heading or landmark counts as lost.
 */
export async function keepFocusAfter(work: Promise<unknown>, ...candidates: FocusCandidate[]): Promise<void> {
  await work
  await nextTick()
  if (isFocusLost() || onPageLandmark()) focusFirst(...candidates)
}

// Focus on the page's heading or landmark is where a restore lands when nothing named was left: a
// dialog closed over an opener the work disabled meanwhile (QA-180's End session). A named
// candidate is the better place once the work is done.
function onPageLandmark(): boolean {
  const active = document.activeElement
  return active !== null && active === pageLandmark()
}

/**
 * The control that opened the menu or sheet `el` sits in, read from the ARIA the overlay itself
 * carries: a menu is labelled by its trigger, a dialog is controlled by it.
 */
function overlayTrigger(el: Element): Element | null {
  const menu = el.closest('[role="menu"][aria-labelledby]')
  if (menu) return document.getElementById(menu.getAttribute('aria-labelledby') ?? '')
  const sheet = el.closest('[role="dialog"][id]')
  if (sheet) return document.querySelector(`[aria-controls="${CSS.escape(sheet.id)}"]`)

  return null
}

// The triggers of every overlay `el` sits in, innermost first: a menu inside the Actions sheet
// closes along with the sheet, and then the sheet's own trigger is the one left. Bounded, so a
// trigger that names its own overlay cannot loop.
function overlayTriggers(el: Element | null): Element[] {
  const triggers: Element[] = []
  for (let trigger = el && overlayTrigger(el); trigger && triggers.length < 3; trigger = overlayTrigger(trigger)) {
    if (triggers.includes(trigger)) break
    triggers.push(trigger)
  }

  return triggers
}

/** A row as a focus target: the row itself when it takes focus, else its first control. */
export function rowFocusTarget(row: Element | null | undefined): FocusCandidate {
  return () => {
    if (!row?.isConnected) return null
    if (isFocusable(row)) return row

    return Array.from(row.querySelectorAll(`${NATIVELY_FOCUSABLE}, [tabindex]`)).find(isFocusable) ?? null
  }
}

// The row's own overflow menu trigger: what is left of a card or row whose button the action disabled.
function rowMenuTrigger(row: Element | null): FocusCandidate {
  return () => row?.querySelector('[aria-haspopup="menu"]') ?? null
}

// The heading of the section a list sits in.
function listHeading(row: Element | null): FocusCandidate {
  const section = row?.closest('section, [role="region"]')
  return () => section?.querySelector('h2, h3') ?? null
}

/**
 * Where focus goes back to when a dialog, the palette or a menu closes (accessibility.md: closing a
 * modal returns focus to its opener). The opener is captured as the overlay opens; on close it is
 * used only if it can still take focus. Then, in order: the triggers of the menus and sheets the
 * opener sat in, innermost first, the overflow trigger of the card or row it sat in, the next and
 * previous row of that list, the list's heading, and the page's heading.
 *
 * Reka returns focus to whatever was focused before it opened, which is the right answer only while
 * that element survives: a menu item that opened the dialog, a button the action disabled, a row the
 * removal took away or a control the result replaced has gone, and the browser drops focus on body.
 */
export function useFocusReturn() {
  let chain: FocusCandidate[] = []

  /** Records the opener, the element focused now, and where focus goes when it has gone. */
  function capture(): void {
    const active = document.activeElement
    const origin = active && active !== document.body ? active : null
    const triggers = overlayTriggers(origin)
    const row = (triggers.at(-1) ?? origin)?.closest(ROW) ?? null
    chain = [
      origin,
      ...triggers,
      rowMenuTrigger(row),
      rowFocusTarget(row?.nextElementSibling),
      rowFocusTarget(row?.previousElementSibling),
      listHeading(row),
    ]
  }

  /**
   * Returns focus, after the DOM has settled from the close, unless something has already taken it:
   * a dialog the action opened next, or the control that replaced the opener.
   */
  async function restore(): Promise<HTMLElement | null> {
    await nextTick()
    if (!isFocusLost()) return null

    return focusFirst(...chain)
  }

  /** A reka content's close-auto-focus handler: its own return is replaced by restore(). */
  function onCloseAutoFocus(event: Event): void {
    event.preventDefault()
    void restore()
  }

  return { capture, restore, onCloseAutoFocus }
}
