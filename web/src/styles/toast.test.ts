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

import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'

// Read from disk, relative to web/ where Vitest runs: a stylesheet imported with ?raw goes through
// Vitest's CSS handling and comes back empty.
const mainCss = readFileSync(resolve(process.cwd(), 'src/styles/main.css'), 'utf8')

// The console's toasts are sonner's, styled in main.css, and the close cross is absolutely
// positioned over the toast's top-right corner. A toast with a close button keeps room for it on
// the right, or a long title or the "View in activity" action runs underneath it (QA-49). jsdom
// applies no stylesheet, so the rule is what is pinned here; measured in Chromium when written.
describe('toast close button', () => {
  it('keeps the right edge clear for the close cross', () => {
    expect(mainCss).toMatch(
      /\.toaster \[data-sonner-toast\]:has\(\[data-close-button\]\) \{\s*padding-right: var\(--space-10\) !important;/,
    )
  })
})

// QA-152: on a phone the cross is a 44 px target in the corner, and the room kept for it grows to
// its 48 px reach plus a gap.
describe('toast close button on a phone', () => {
  const phone = mainCss.slice(mainCss.indexOf('@media (max-width: 768px) {\n  .toaster'))

  it('makes the close cross 44px and keeps the content clear of it', () => {
    expect(phone).toMatch(/\[data-sonner-toast\]:has\(\[data-close-button\]\) \{\s*padding-right: calc\(var\(--space-12\) \+ var\(--space-2\)\) !important;/)
    expect(phone).toMatch(/\.toaster \[data-close-button\] \{[^}]*width: 44px !important;\s*height: 44px !important;/)
  })
})

// QA-116: on a phone a detail page's action bar is fixed to the bottom, and a toast covered it.
// Toasts end above the bar, measured by the same height the page's own padding uses.
describe('toasts over the fixed action bar', () => {
  it('lifts the toaster above the bar by the bar height', () => {
    expect(mainCss).toMatch(/body\.has-fixed-actionbar \{\s*--fixed-actionbar-height: calc\(44px/)
    expect(mainCss).toMatch(
      /body\.has-fixed-actionbar \[data-sonner-toaster\]\.toaster\[data-y-position="bottom"\] \{\s*bottom: calc\(var\(--fixed-actionbar-height\) \+ var\(--space-3\)\) !important;/,
    )
    expect(mainCss).toMatch(/body\.has-fixed-actionbar \.shell__content \{\s*padding-bottom: calc\(var\(--fixed-actionbar-height\)/)
  })
})
