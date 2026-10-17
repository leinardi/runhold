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

import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import AnsiText from './AnsiText.vue'
import source from './AnsiText.vue?raw'

const E = '\u001b'

// The line as rendered, spaces included: text() trims each element, and the root is a fragment.
function rendered(wrapper: ReturnType<typeof mount>) {
  return wrapper.findAll('span, mark').map((part) => part.element.textContent).join('')
}

function spans(text: string) {
  return mount(AnsiText, { props: { text } }).findAll('span')
}

// The declarations of one rule in the component's stylesheet, as written.
function rule(selector: string): string | undefined {
  const escaped = selector.replace(/[.-]/g, (char) => `\\${char}`)
  return new RegExp(`(?:^|\\n)${escaped} \\{([^}]*)\\}`).exec(source)?.[1].trim()
}

describe('AnsiText', () => {
  it('renders each segment as a span with its classes', () => {
    const rendered = spans(`${E}[1;97;41mFATAL${E}[0m ${E}[3;4mdetail`)

    expect(rendered.map((span) => span.element.textContent)).toEqual(['FATAL', ' ', 'detail'])
    expect(rendered.map((span) => span.classes())).toEqual([
      ['ansi', 'ansi-fg-bright-white', 'ansi-bg-red', 'ansi-bold'],
      ['ansi'],
      ['ansi', 'ansi-italic', 'ansi-deco-underline'],
    ])
  })

  it('takes a dim span\'s colour from its ANSI foreground, not the inherited one', () => {
    const [span] = spans(`${E}[2;31mfaded`)

    expect(span.classes()).toEqual(['ansi', 'ansi-fg-red', 'ansi-dim'])
    expect(rule('.ansi-fg-red')).toBe('--ansi-fg: var(--ansi-red);')
    expect(rule('.ansi-dim')).toBe('color: color-mix(in oklch, var(--ansi-fg, var(--term-fg)) 60%, transparent);')
    expect(rule('.ansi')).toBe('color: var(--ansi-fg, inherit);\n  background: var(--ansi-bg, transparent);')
  })

  it('gives underline and strike together one composite class', () => {
    const [span] = spans(`${E}[4;9mboth`)

    expect(span.classes()).toEqual(['ansi', 'ansi-deco-underline-strike'])
    expect(span.classes()).not.toContain('ansi-deco-underline')
    expect(span.classes()).not.toContain('ansi-deco-strike')
    expect(rule('.ansi-deco-underline-strike')).toBe('text-decoration-line: underline line-through;')
  })

  it('renders markup as text', () => {
    const wrapper = mount(AnsiText, { props: { text: `${E}[31m<img src=x onerror=alert(1)>` } })

    expect(wrapper.find('img').exists()).toBe(false)
    expect(wrapper.text()).toBe('<img src=x onerror=alert(1)>')
  })

  it('marks every case-insensitive match of the search', () => {
    const wrapper = mount(AnsiText, { props: { text: 'Error: error again', highlight: 'ERROR' } })

    expect(wrapper.findAll('mark.hl').map((mark) => mark.text())).toEqual(['Error', 'error'])
    expect(rendered(wrapper)).toBe('Error: error again')
  })

  it('keeps a match its colours, even across two ANSI segments', () => {
    const wrapper = mount(AnsiText, { props: { text: `${E}[31mfail${E}[32med ok`, highlight: 'ailed' } })
    const marks = wrapper.findAll('mark')

    expect(marks.map((mark) => mark.text())).toEqual(['ail', 'ed'])
    expect(marks.map((mark) => mark.classes())).toEqual([
      ['ansi', 'hl', 'ansi-fg-red'],
      ['ansi', 'hl', 'ansi-fg-green'],
    ])
    expect(rendered(wrapper)).toBe('failed ok')
  })

  it('matches the search literally, never as a pattern', () => {
    const wrapper = mount(AnsiText, { props: { text: 'axb a.b (x', highlight: 'a.b' } })

    expect(wrapper.findAll('mark').map((mark) => mark.text())).toEqual(['a.b'])
    expect(mount(AnsiText, { props: { text: 'a (x', highlight: '(x' } }).find('mark').text()).toBe('(x')
  })

  it('marks nothing for a blank search', () => {
    expect(mount(AnsiText, { props: { text: 'a b', highlight: '  ' } }).find('mark').exists()).toBe(false)
  })

  it('highlights as text, never as markup', () => {
    const wrapper = mount(AnsiText, { props: { text: '<img src=x onerror=alert(1)>', highlight: 'img' } })

    expect(wrapper.find('img').exists()).toBe(false)
    expect(wrapper.get('mark.hl').text()).toBe('img')
    expect(source).not.toContain('v-html')
    expect(rule('.ansi.hl')).toBe('background: var(--warn-bg);\n  color: var(--warn-fg);\n  border-radius: var(--radius-xs);')
  })

  it('renders a line with no escapes as one plain span', () => {
    const rendered = spans('plain line')

    expect(rendered).toHaveLength(1)
    expect(rendered[0].classes()).toEqual(['ansi'])
    expect(rendered[0].text()).toBe('plain line')
  })
})
