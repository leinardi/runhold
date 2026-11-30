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

// QA-134: at 1440 the Images table was 1416 px in a 1154 px wrapper, its pinned Actions column over
// the columns before it. jsdom lays nothing out, so the rules that let its cells wrap are what is
// pinned here; measured in Chromium against the demo at 1440 when written (1365 px before, 1154
// after).
function css(path: string): string {
  return readFileSync(resolve(process.cwd(), path), 'utf8')
}

describe('the Images table fits its wrapper', () => {
  it('lets its state and release pills wrap', () => {
    expect(css('src/styles/tables.css'))
      .toMatch(/\.imgtbl td \.pill,\s*\.imgtbl td \.update-badge \{\s*white-space: normal;/)
  })

  it('lets the last-check age wrap', () => {
    const rule = /\.imgtbl \.lc \{([^}]*)\}/.exec(css('src/components/resources/ImagesTable.vue'))
    expect(rule?.[1]).toBeDefined()
    expect(rule?.[1]).not.toContain('nowrap')
  })

  // The lab re-check: with live data the narrowest table was still 28 px wider than the wrapper.
  it('gives its body cells the tighter gutter', () => {
    expect(css('src/styles/tables.css'))
      .toMatch(/\.tbl\.imgtbl > tbody > tr > td \{\s*padding-left: var\(--space-2\);\s*padding-right: var\(--space-2\);/)
  })

  it('breaks a registry with no space in it', () => {
    expect(css('src/components/resources/ImagesTable.vue'))
      .toMatch(/\.imgtbl \.reg \{[^}]*overflow-wrap: anywhere;/)
  })
})
