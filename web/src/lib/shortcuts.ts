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

// fallow-ignore-next-line complexity
function detectMacPlatform(): boolean {
  if (typeof navigator === 'undefined') return false

  const nav = navigator as Navigator & { userAgentData?: { platform?: string } }
  const platform = nav.userAgentData?.platform || navigator.platform || navigator.userAgent || ''

  return /Mac|iP(hone|ad)/.test(platform)
}

const isMacPlatform = detectMacPlatform()
export const commandPaletteShortcutLabel = isMacPlatform ? '⌘K' : 'Ctrl+K'

// The conflict rule from docs/features/ui/keyboard-shortcuts.md: a shortcut must never fire while
// the operator is typing. A terminal pane counts as typing — every keystroke in it belongs to the
// shell on the other end, so `x` inside xterm must reach the process rather than open a removal
// preflight. xterm.js focuses a helper textarea inside `.xterm`, which the tag check catches on its
// own; the ancestor check also covers the renderer element itself holding focus.
//
// Shared rather than restated per handler: `?` and the contextual keys are governed by the same
// sentence in the spec, and two copies of it are two chances to update only one.
const TYPING_TAGS = new Set(['input', 'textarea', 'select'])

export function isTypingTarget(): boolean {
  const el = document.activeElement
  if (!el) return false
  if (el.closest('.xterm')) return true
  if (TYPING_TAGS.has(el.tagName.toLowerCase())) return true

  return Boolean((el as HTMLElement).isContentEditable)
}
