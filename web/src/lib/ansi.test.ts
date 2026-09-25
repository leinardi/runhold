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
import { ansiSegments, normalizeAnsi, stripAnsi } from './ansi'

const E = '\u001b'

// One segment of text styled by classes, the way ansiSegments returns it.
function seg(text: string, ...classes: string[]) {
  return { text, classes }
}

describe('normalizeAnsi: 8-bit forms', () => {
  it('reads a C1 CSI as a whole SGR, not as a lone byte', () => {
    expect(normalizeAnsi('\u009b31mERROR')).toBe(`${E}[31mERROR`)
    expect(ansiSegments('\u009b31mERROR')).toEqual([seg('ERROR', 'ansi-fg-red')])
  })

  it('removes a C1 OSC whole, however it is terminated', () => {
    expect(normalizeAnsi('a\u009d0;title\u009cb')).toBe('ab')
    expect(normalizeAnsi('a\u009d0;title\u0007b')).toBe('ab')
    expect(normalizeAnsi(`a\u009d0;title${E}\\b`)).toBe('ab')
  })

  it('removes an unterminated OSC to the end of the line', () => {
    expect(normalizeAnsi('a\u009d0;title and the rest')).toBe('a')
    expect(normalizeAnsi(`a${E}]0;title and the rest`)).toBe('a')
  })

  it.each([
    ['DCS', '\u0090'],
    ['SOS', '\u0098'],
    ['PM', '\u009e'],
    ['APC', '\u009f'],
  ])('removes a C1 %s whole, and an unterminated one to the end of the line', (_name, introducer) => {
    expect(normalizeAnsi(`a${introducer}payload\u009cb`)).toBe('ab')
    expect(normalizeAnsi(`a${introducer}payload${E}\\b`)).toBe('ab')
    expect(normalizeAnsi(`a${introducer}payload and the rest`)).toBe('a')
  })

  it('removes a C1 byte that introduces nothing', () => {
    expect(normalizeAnsi('a\u0085b\u009cc')).toBe('abc')
  })
})

describe('normalizeAnsi: string terminators', () => {
  it('ends an OSC at BEL', () => {
    expect(normalizeAnsi(`${E}]0;title\u0007visible`)).toBe('visible')
  })

  it.each([
    ['DCS', `${E}P`, '\u0090'],
    ['SOS', `${E}X`, '\u0098'],
    ['PM', `${E}^`, '\u009e'],
    ['APC', `${E}_`, '\u009f'],
  ])('keeps BEL inside a %s payload', (_name, sevenBit, eightBit) => {
    expect(normalizeAnsi(`${sevenBit}hidden\u0007still-hidden${E}\\visible`)).toBe('visible')
    expect(normalizeAnsi(`${eightBit}hidden\u0007still-hidden\u009cvisible`)).toBe('visible')
    expect(normalizeAnsi(`${sevenBit}hidden\u0007still-hidden`)).toBe('')
  })
})

describe('normalizeAnsi: 7-bit forms', () => {
  it('removes cursor moves and private-mode CSIs', () => {
    expect(normalizeAnsi(`a${E}[2Ab${E}[10;5Hc${E}[Kd`)).toBe('abcd')
    expect(normalizeAnsi(`${E}[?25lhidden cursor${E}[?25h`)).toBe('hidden cursor')
  })

  it('does not read a private or intermediate m final as SGR', () => {
    expect(normalizeAnsi(`${E}[?31mx`)).toBe('x')
    expect(normalizeAnsi(`${E}[31 mx`)).toBe('x')
  })

  it('removes an OSC 8 hyperlink and keeps its label', () => {
    expect(normalizeAnsi(`${E}]8;;https://example.com${E}\\link${E}]8;;${E}\\`)).toBe('link')
  })

  it('removes charset and keypad escapes, and a bare trailing ESC', () => {
    expect(normalizeAnsi(`${E}(Bplain${E}=`)).toBe('plain')
    expect(normalizeAnsi(`plain${E}`)).toBe('plain')
    expect(normalizeAnsi(`plain${E}(`)).toBe('plain')
  })

  it('removes CR, BS, BEL, DEL and the other C0 controls, and keeps TAB', () => {
    expect(normalizeAnsi('a\rb\bc\u0007d\u007fe\u0000f\u001ag')).toBe('abcdefg')
    expect(normalizeAnsi('a\tb')).toBe('a\tb')
  })

  it('removes an unterminated CSI to the end of the line', () => {
    expect(normalizeAnsi(`ok${E}[32`)).toBe('ok')
    expect(normalizeAnsi(`ok${E}[`)).toBe('ok')
  })

  it('removes a CSI broken by a byte it cannot hold, and keeps that byte', () => {
    expect(normalizeAnsi(`${E}[31é`)).toBe('é')
  })
})

describe('normalizeAnsi: SGR parameters', () => {
  it('reads an empty sequence and every empty parameter as a reset', () => {
    expect(normalizeAnsi(`${E}[31mred ${E}[mplain`)).toBe(`${E}[31mred ${E}[0mplain`)
    expect(ansiSegments(`${E}[31mred ${E}[mplain`)).toEqual([seg('red ', 'ansi-fg-red'), seg('plain')])
    expect(normalizeAnsi(`${E}[1;;31mX`)).toBe(`${E}[1m${E}[0m${E}[31mX`)
    expect(ansiSegments(`${E}[1;;31mX`)).toEqual([seg('X', 'ansi-fg-red')])
    expect(normalizeAnsi(`${E}[;31mX`)).toBe(`${E}[0m${E}[31mX`)
    expect(ansiSegments(`${E}[;31mX`)).toEqual([seg('X', 'ansi-fg-red')])
  })

  it.each([
    ['31;0', `${E}[31m${E}[0m`, []],
    ['1;22', `${E}[1m${E}[22m`, []],
    ['31;39', `${E}[31m${E}[39m`, []],
    ['1;0;31', `${E}[1m${E}[0m${E}[31m`, ['ansi-fg-red']],
    ['0;1', `${E}[0m${E}[1m`, ['ansi-bold']],
    ['38;5;208;0', `${E}[38;5;208m${E}[0m`, []],
  ])('applies %s in its own order', (params, normalized, classes) => {
    expect(normalizeAnsi(`${E}[${params}mX`)).toBe(`${normalized}X`)
    expect(ansiSegments(`${E}[${params}mX`)).toEqual([seg('X', ...classes)])
  })

  it('drops 21, which is neither a bold reset nor an underline here', () => {
    expect(normalizeAnsi(`${E}[1m${E}[21mX`)).toBe(`${E}[1mX`)
    expect(ansiSegments(`${E}[1m${E}[21mX`)).toEqual([seg('X', 'ansi-bold')])
  })

  it('drops blink and the other unsupported parameters, and a sequence of only those', () => {
    expect(normalizeAnsi(`${E}[5;31;6;51mX`)).toBe(`${E}[31mX`)
    expect(normalizeAnsi(`${E}[5mX`)).toBe('X')
  })

  it.each([
    ['38;5;999;1'],
    ['1;38;5'],
    ['38;2;300;0;0;1'],
    ['1;38;2;1;2'],
    ['48;5;256;1'],
    ['38;9;1'],
  ])('ignores the malformed extended colour in %s and keeps its neighbour', (params) => {
    expect(normalizeAnsi(`${E}[${params}mX`)).toBe(`${E}[1mX`)
    expect(ansiSegments(`${E}[${params}mX`)).toEqual([seg('X', 'ansi-bold')])
  })

  it('drops a whole sequence that uses colon sub-parameters', () => {
    expect(normalizeAnsi(`${E}[1m${E}[38:5:208mX`)).toBe(`${E}[1mX`)
    expect(ansiSegments(`${E}[1m${E}[38:5:208mX`)).toEqual([seg('X', 'ansi-bold')])
  })

  it('keeps a valid extended colour as one sequence', () => {
    expect(normalizeAnsi(`${E}[1;38;5;208;48;2;1;2;3mX`)).toBe(`${E}[1m${E}[38;5;208m${E}[48;2;1;2;3mX`)
  })
})

describe('ansiSegments', () => {
  it('maps extended colours to the nearest of the 16', () => {
    expect(ansiSegments(`${E}[38;5;208mX`)).toEqual([seg('X', 'ansi-fg-yellow')])
    expect(ansiSegments(`${E}[38;2;120;90;255mX`)).toEqual([seg('X', 'ansi-fg-bright-blue')])
    expect(ansiSegments(`${E}[38;5;9mX`)).toEqual([seg('X', 'ansi-fg-bright-red')])
    expect(ansiSegments(`${E}[48;5;0mX`)).toEqual([seg('X', 'ansi-bg-black')])
  })

  it('renders FATAL as bold bright white on red', () => {
    expect(ansiSegments(`${E}[1;97;41mFATAL${E}[0m rest`)).toEqual([
      seg('FATAL', 'ansi-fg-bright-white', 'ansi-bg-red', 'ansi-bold'),
      seg(' rest'),
    ])
  })

  it('resolves reverse against the log surface defaults', () => {
    expect(ansiSegments(`${E}[31;7mX`)).toEqual([seg('X', 'ansi-fg-default-bg', 'ansi-bg-red')])
    expect(ansiSegments(`${E}[7mX`)).toEqual([seg('X', 'ansi-fg-default-bg', 'ansi-bg-default-fg')])
    expect(ansiSegments(`${E}[32;44;7mX`)).toEqual([seg('X', 'ansi-fg-blue', 'ansi-bg-green')])
    expect(ansiSegments(`${E}[2;7mX`)).toEqual([seg('X', 'ansi-fg-default-bg', 'ansi-bg-default-fg', 'ansi-dim')])
  })

  it('shows hidden text', () => {
    expect(ansiSegments(`${E}[8msecret`)).toEqual([seg('secret')])
  })

  it('carries bold, dim and italic', () => {
    expect(ansiSegments(`${E}[1;2;3mX${E}[23mY`)).toEqual([
      seg('X', 'ansi-bold', 'ansi-dim', 'ansi-italic'),
      seg('Y', 'ansi-bold', 'ansi-dim'),
    ])
  })

  it('combines line decorations into one class and steps them down', () => {
    expect(ansiSegments(`${E}[4mX`)).toEqual([seg('X', 'ansi-deco-underline')])
    expect(ansiSegments(`${E}[9mX`)).toEqual([seg('X', 'ansi-deco-strike')])
    expect(ansiSegments(`${E}[53mX`)).toEqual([seg('X', 'ansi-deco-overline')])
    expect(ansiSegments(`${E}[4;9mX`)).toEqual([seg('X', 'ansi-deco-underline-strike')])
    expect(ansiSegments(`${E}[4;53mX`)).toEqual([seg('X', 'ansi-deco-underline-overline')])
    expect(ansiSegments(`${E}[9;53mX`)).toEqual([seg('X', 'ansi-deco-strike-overline')])
    expect(ansiSegments(`${E}[4;9;53ma${E}[24mb${E}[29mc${E}[55md`)).toEqual([
      seg('a', 'ansi-deco-underline-strike-overline'),
      seg('b', 'ansi-deco-strike-overline'),
      seg('c', 'ansi-deco-overline'),
      seg('d'),
    ])
  })

  it('merges neighbouring runs styled alike', () => {
    expect(ansiSegments(`a${E}[0mb${E}[31mc${E}[31md`)).toEqual([seg('ab'), seg('cd', 'ansi-fg-red')])
  })

  it('keeps markup as literal text', () => {
    const markup = '<img src=x onerror=alert(1)>'
    expect(normalizeAnsi(markup)).toBe(markup)
    expect(ansiSegments(markup)).toEqual([seg(markup)])
  })

  it('returns no segment for an empty line', () => {
    expect(ansiSegments('')).toEqual([])
  })
})

describe('stripAnsi', () => {
  it('returns the text with every escape removed', () => {
    expect(stripAnsi(`status=${E}[32m200${E}[0m`)).toBe('status=200')
    expect(stripAnsi(`\u009b1;31mERROR${E}[m connection refused${E}]0;t\u0007`)).toBe('ERROR connection refused')
    expect(stripAnsi('plain line')).toBe('plain line')
  })
})
