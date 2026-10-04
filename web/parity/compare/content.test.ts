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
// @vitest-environment node

import { describe, expect, it } from 'vitest'

import { normalizeTree } from '../normalize.ts'
import { parseAriaSnapshot } from './ariaTree.ts'
import { compareContent, textChange, type RegionTrees } from './content.ts'

function trees(main: string): RegionTrees {
  return { sidebar: [], banner: [], 'shell-alerts': [], main: normalizeTree(parseAriaSnapshot(main)), dialogs: [] }
}

function diff(proto: string, vue: string) {
  return compareContent(trees(proto), trees(vue), ['main']).map((f) => `${f.kind} ${f.path} | ${f.detail}`)
}

describe('parseAriaSnapshot', () => {
  it('reads roles, names, attributes, inline text and quoted keys', () => {
    const [heading, button, para] = parseAriaSnapshot(
      ['- heading "Workloads" [level=1]', '- button "Open x":', '  - text: x', "- 'paragraph \"a: b\"': \"quoted: value\""].join('\n'),
    )
    expect(heading).toMatchObject({ role: 'heading', name: 'Workloads', attrs: ['level=1'] })
    expect(button?.children).toEqual([{ role: 'text', name: 'x', attrs: [], children: [] }])
    expect(para).toMatchObject({ role: 'paragraph', name: 'a: b', children: [{ role: 'text', name: 'quoted: value' }] })
  })

  it('drops properties such as /url', () => {
    expect(parseAriaSnapshot('- link "Docs":\n  - /url: /docs')).toEqual([{ role: 'link', name: 'Docs', attrs: [], children: [] }])
  })
})

describe('compareContent', () => {
  it('finds nothing between equivalent markup', () => {
    // A link reads as a button, a paragraph as its text, and a decorative icon as nothing.
    const proto = '- button "Workloads":\n  - img\n  - text: Workloads\n- text: Intro'
    const vue = '- link "Workloads":\n  - /url: /workloads\n- paragraph: Intro'
    expect(diff(proto, vue)).toEqual([])
  })

  it('reports one missing row instead of a cascade of changes', () => {
    const proto = '- button "a"\n- button "b"\n- button "c"'
    const vue = '- button "a"\n- button "c"'
    expect(diff(proto, vue)).toEqual(['missing main | button "b"'])
  })

  it('reports a renamed element, an extra one and a changed state', () => {
    const proto = '- heading "Nodes" [level=1]\n- button "More actions for x"'
    const vue = '- heading "Nodes" [level=2]\n- button "More actions"\n- button "Export"'
    expect(diff(proto, vue)).toEqual([
      'attrs main > heading "Nodes" | [level=1] → [level=2]',
      'changed main | button "More actions for x" → "More actions"',
      'extra main | button "Export"',
    ])
  })

  it('does not report a row renamed only because its cells changed', () => {
    const proto = '- row "castor 2025-11-04":\n  - cell "castor"\n  - cell "2025-11-04"'
    const vue = '- row "castor 11/4/2025":\n  - cell "castor"\n  - cell "11/4/2025"'
    expect(diff(proto, vue)).toEqual(['changed main > row "castor 2025-11-04" | cell "2025-11-04" → "11/4/2025"'])
  })

  it('treats the prototype reconnect countdown as one value', () => {
    expect(diff('- text: retry in 3s · attempt 3', '- text: retry in 2s · attempt 4')).toEqual([])
  })
})

describe('textChange', () => {
  it('cuts the shared start and end down to some context', () => {
    const before = `${'x'.repeat(60)} Uptime — ${'y'.repeat(60)}`
    const after = `${'x'.repeat(60)} Uptime 0m ${'y'.repeat(60)}`
    expect(textChange(before, after)).toBe(`"…${'x'.repeat(16)} Uptime — ${'y'.repeat(23)}…" → "…${'x'.repeat(16)} Uptime 0m ${'y'.repeat(23)}…"`)
  })
})
