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

// Which contextual-shortcut registration a keypress reaches. The registrations themselves live in
// useShortcutContext; this is only the precedence between them, kept apart so it can be read — and
// changed — as one rule.

// Where a registration lives in the DOM, which is what decides whether it currently owns the
// keyboard — see isEligible.
export type OwnerRef = () => Element | null

// A surface whose registrations outrank the page's without being an overlay. The runtime panel is
// docked beside the page rather than over it, so it is not in OVERLAY_SELECTOR — yet while it is
// open its letters must reach it, whatever the page has registered since.
export type ShortcutSurface = 'panel'

export interface StackEntry<T> {
  value: T
  owner: OwnerRef | null
  surface?: ShortcutSurface
}

// Anything that takes the keyboard away from the surface behind it: dialogs (role="dialog"/
// "alertdialog" from Reka, aria-modal from our own overlay), and the menus and selects whose own
// single-letter typeahead would otherwise collide with the letter actions.
//
// Read from the DOM rather than from a counter every one of them would have to remember to
// increment: a shared counter is exactly the bookkeeping one new dialog forgets, and forgetting it
// leaves the surface behind live to j/k and to `x`. `[data-state="closed"]` is excluded because the
// house dialogs animate out and stay mounted while they do — an overlay on its way off screen must
// not still own the keyboard.
const OVERLAY_SELECTOR = [
  '[role="dialog"]',
  '[role="alertdialog"]',
  '[aria-modal="true"]',
  '[role="menu"]',
  '[role="listbox"]',
].map((role) => `${role}:not([data-state="closed"])`).join(', ')

// Open overlays in document order. Portalled content is appended to the body, so the last one is the
// frontmost — the confirmation over the panel, not the panel.
//
// A menu or listbox nested inside a dialog deliberately outranks the dialog containing it: while a
// select is open inside a dialog, an `r` typed for its typeahead must not also run the dialog's
// Restart. That the surface's own registration goes inert for as long as the select is open is the
// point, not a side effect.
export function openOverlays(): Element[] {
  if (typeof document === 'undefined') return []

  return Array.from(document.querySelectorAll(OVERLAY_SELECTOR))
}

// Whether a registration owns the keyboard right now, decided from where it sits in the document at
// this moment rather than from anything captured when it registered. Capturing was tried and is
// wrong: a page mounted while an unrelated overlay happened to be up — a detail page deep-linked
// with ?runtime=logs, a destination navigated to while the previous dialog animates out — would be
// judged against a condition that never recurs, and its shortcuts would be dead for good, silently.
//
// With an overlay open, only a registration inside the frontmost one answers: the list underneath
// must not move under j/k, and an `x` read off the shortcut overlay must not open a removal
// preflight behind it. With none open, any registration still in the document answers; one whose
// surface has been unmounted answers nothing.
function isEligible<T>(entry: StackEntry<T>, front: Element | null): boolean {
  const el = entry.owner?.() ?? null

  if (el !== null && !el.isConnected) return false
  if (front === null) return true

  return el !== null && front.contains(el)
}

function targetAmong<T>(entries: readonly StackEntry<T>[], front: Element | null): T | null {
  for (let idx = entries.length - 1; idx >= 0; idx -= 1) {
    if (isEligible(entries[idx], front)) return entries[idx].value
  }

  return null
}

// The registration a keypress goes to, in an explicit order rather than by who registered last:
//
//  1. an open overlay: only a registration inside the frontmost one — dialogs are unchanged;
//  2. otherwise the newest panel-surface registration whose owner is in the document. A page that
//     binds its actions re-registers on every reactive change, so "newest" alone would hand the
//     letters back to the page behind an open panel the moment anything on it moved;
//  3. otherwise the newest eligible registration, as ever.
//
// A panel registration must name an owner to take part in step 2: with none there is nothing to
// say whether the panel is still on screen.
export function dispatchTarget<T>(entries: readonly StackEntry<T>[]): T | null {
  const overlays = openOverlays()
  const front = overlays[overlays.length - 1] ?? null
  if (front !== null) return targetAmong(entries, front)

  for (let idx = entries.length - 1; idx >= 0; idx -= 1) {
    const entry = entries[idx]
    if (entry.surface === 'panel' && entry.owner?.()?.isConnected === true) return entry.value
  }

  return targetAmong(entries, null)
}
