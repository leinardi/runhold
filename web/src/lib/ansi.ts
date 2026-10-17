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

import {
  createColorPalette,
  defaultNamedColorsMap,
  namedColors,
  parseAnsiSequences,
  type Color,
  type ColorName,
  type ParseToken,
} from 'ansi-sequence-parser'

// Log output is untrusted. normalizeAnsi reduces a line to its text plus canonical 7-bit SGR
// sequences, each carrying exactly one operation, and everything else an escape can do is removed
// here, before the parser sees it. The parser only carries state across those sequences: it leaves
// any other escape inside its text, drops a lone C1 introducer but keeps its payload, ignores empty
// parameters, and applies every reset in one sequence before every setter.

const ESC = 0x1b
const BEL = 0x07
const TAB = 0x09
const DEL = 0x7f
const C1_CSI = 0x9b
const C1_OSC = 0x9d
const C1_ST = 0x9c
// DCS, SOS, PM and APC: control strings that only a string terminator ends.
const C1_STRINGS = new Set([0x90, 0x98, 0x9e, 0x9f])
// The same four in 7-bit form: ESC P, ESC X, ESC ^, ESC _.
const ESC_STRINGS = new Set([0x50, 0x58, 0x5e, 0x5f])
const ESC_CSI = 0x5b // [
const ESC_OSC = 0x5d // ]
const BACKSLASH = 0x5c


// The SGR parameters Runhold renders. Everything else is dropped, 21 included: the parser reads it
// as "bold off", xterm and ECMA-48 as double underline.
const SUPPORTED_SGR = new Set([0, 1, 2, 3, 4, 7, 8, 9, 22, 23, 24, 27, 28, 29, 39, 49, 53, 55])

// A C0 control other than TAB, DEL, or a C1 byte: everything normalizeAnsi acts on.
function isControl(code: number): boolean {
  return (code < 0x20 && code !== TAB) || (code >= DEL && code <= 0x9f)
}

// A line with no control character, which is most of them, is returned as it is.
function hasControl(text: string): boolean {
  for (let index = 0; index < text.length; index++) {
    if (isControl(text.charCodeAt(index))) return true
  }
  return false
}

function isSupported(code: number): boolean {
  return SUPPORTED_SGR.has(code)
    || (code >= 30 && code <= 37)
    || (code >= 40 && code <= 47)
    || (code >= 90 && code <= 97)
    || (code >= 100 && code <= 107)
}

function isByte(param: string | undefined): param is string {
  return param !== undefined && /^\d+$/.test(param) && Number(param) <= 255
}

// Re-emits one SGR's parameters as a run of sequences, one operation each, in their original
// order. An empty parameter is 0, as a terminal reads it.
function normalizeSgr(params: string): string {
  if (params.includes(':')) return ''
  const codes = params.split(';').map((param) => param || '0')
  let out = ''
  let index = 0
  while (index < codes.length) {
    const code = Number(codes[index])
    index++
    if (code === 38 || code === 48) {
      const mode = codes[index]
      if (mode === '5') {
        const colour = codes[index + 1]
        index += Math.min(2, codes.length - index)
        if (isByte(colour)) out += `\u001b[${code};5;${Number(colour)}m`
      } else if (mode === '2') {
        const rgb = codes.slice(index + 1, index + 4)
        index += Math.min(4, codes.length - index)
        if (rgb.length === 3 && rgb.every(isByte)) out += `\u001b[${code};2;${rgb.map(Number).join(';')}m`
      } else if (mode !== undefined) {
        index++
      }
      continue
    }
    if (isSupported(code)) out += `\u001b[${code}m`
  }
  return out
}

// Where a control string's payload ends: past its terminator, or at the end of the line.
function skipControlString(text: string, from: number, belEnds: boolean): number {
  for (let index = from; index < text.length; index++) {
    const code = text.charCodeAt(index)
    if (code === C1_ST || (belEnds && code === BEL)) return index + 1
    if (code === ESC && text.charCodeAt(index + 1) === BACKSLASH) return index + 2
  }
  return text.length
}

// Consumes a CSI whose introducer ends just before from. An SGR is re-emitted through
// normalizeSgr; any other complete CSI is removed. One cut off by the end of the line is removed
// to that end. One broken by a byte a CSI cannot hold is removed up to that byte, which is then
// read as ordinary input.
function readCsi(text: string, from: number): { end: number; out: string } {
  let index = from
  let intermediates = false
  let outOfOrder = false
  while (index < text.length) {
    const code = text.charCodeAt(index)
    if (code >= 0x30 && code <= 0x3f) {
      if (intermediates) outOfOrder = true
    } else if (code >= 0x20 && code <= 0x2f) {
      intermediates = true
    } else {
      break
    }
    index++
  }
  if (index >= text.length) return { end: text.length, out: '' }
  const final = text.charCodeAt(index)
  if (final < 0x40 || final > 0x7e) return { end: index, out: '' }
  const params = text.slice(from, index)
  const sgr = final === 0x6d && !intermediates && !outOfOrder && /^[\d:;]*$/.test(params)
  return { end: index + 1, out: sgr ? normalizeSgr(params) : '' }
}

// Consumes an escape that is not a CSI or a control string: intermediates and a final byte
// (ESC ( B, ESC =). ESC followed by anything else is removed on its own.
function skipEscape(text: string, from: number): number {
  let index = from
  while (index < text.length) {
    const code = text.charCodeAt(index)
    if (code < 0x20 || code > 0x2f) break
    index++
  }
  if (index >= text.length) return text.length
  const final = text.charCodeAt(index)
  return final >= 0x30 && final <= 0x7e ? index + 1 : index
}

// Returns the line's text with only canonical 7-bit SGR sequences left, one operation each.
export function normalizeAnsi(text: string): string {
  if (!hasControl(text)) return text
  let out = ''
  let index = 0
  while (index < text.length) {
    const code = text.charCodeAt(index)
    if (code === ESC) {
      const next = text.charCodeAt(index + 1)
      if (next === ESC_CSI) {
        const csi = readCsi(text, index + 2)
        out += csi.out
        index = csi.end
      } else if (next === ESC_OSC) {
        index = skipControlString(text, index + 2, true)
      } else if (ESC_STRINGS.has(next)) {
        index = skipControlString(text, index + 2, false)
      } else {
        index = skipEscape(text, index + 1)
      }
    } else if (code === C1_CSI) {
      const csi = readCsi(text, index + 1)
      out += csi.out
      index = csi.end
    } else if (code === C1_OSC) {
      index = skipControlString(text, index + 1, true)
    } else if (C1_STRINGS.has(code)) {
      index = skipControlString(text, index + 1, false)
    } else if (isControl(code)) {
      index++
    } else {
      out += text[index]
      index++
    }
  }
  return out
}

// The line as search and download see it: its text, with every escape removed. After
// normalizeAnsi the only ESC left opens a canonical SGR, which runs to its m.
export function stripAnsi(text: string): string {
  const normalized = normalizeAnsi(text)
  let out = ''
  let index = 0
  for (let escape = normalized.indexOf('\u001b'); escape !== -1; escape = normalized.indexOf('\u001b', index)) {
    out += normalized.slice(index, escape)
    index = normalized.indexOf('m', escape) + 1
  }
  return out + normalized.slice(index)
}

export interface AnsiSegment {
  text: string
  classes: string[]
}

const palette = createColorPalette()

function hexToRgb(hex: string): [number, number, number] | null {
  const match = /^#([\da-f]{2})([\da-f]{2})([\da-f]{2})$/i.exec(hex)
  if (!match) return null
  return [parseInt(match[1], 16), parseInt(match[2], 16), parseInt(match[3], 16)]
}

// Redmean: a cheap weighted RGB distance that tracks perceived difference far better than a plain
// Euclidean one, which is all picking one of 16 colours needs.
function redmean(a: [number, number, number], b: [number, number, number]): number {
  const mean = (a[0] + b[0]) / 2
  const red = a[0] - b[0]
  const green = a[1] - b[1]
  const blue = a[2] - b[2]
  return (2 + mean / 256) * red * red + 4 * green * green + (2 + (255 - mean) / 256) * blue * blue
}

const NAMED_RGB = namedColors.map((name) => ({ name, rgb: hexToRgb(defaultNamedColorsMap[name])! }))

// Every colour lands on one of the 16 named ones, each of which has a --ansi-* token.
function colourName(colour: Color | null): ColorName | null {
  if (!colour) return null
  if (colour.type === 'named') return colour.name
  if (colour.type === 'table' && colour.index >= 0 && colour.index < namedColors.length) {
    return namedColors[colour.index]
  }
  // normalizeAnsi keeps only valid indexes and components, so the palette always has an answer;
  // should it not, the colour is the default.
  const hex = palette.value(colour) as string | undefined
  const rgb = hex ? hexToRgb(hex) : null
  if (!rgb) return null
  let nearest = NAMED_RGB[0]
  for (const candidate of NAMED_RGB) {
    if (redmean(rgb, candidate.rgb) < redmean(rgb, nearest.rgb)) nearest = candidate
  }
  return nearest.name
}

// brightRed → bright-red, the token's spelling.
function kebab(name: ColorName): string {
  return name.replace(/[A-Z]/g, (letter) => `-${letter.toLowerCase()}`)
}

function tokenClasses(token: ParseToken): string[] {
  const foreground = colourName(token.foreground)
  const background = colourName(token.background)
  const classes: string[] = []
  // Reverse swaps the effective colours, so an unset side swaps in the log surface's own default.
  if (token.decorations.has('reverse')) {
    classes.push(background ? `ansi-fg-${kebab(background)}` : 'ansi-fg-default-bg')
    classes.push(foreground ? `ansi-bg-${kebab(foreground)}` : 'ansi-bg-default-fg')
  } else {
    if (foreground) classes.push(`ansi-fg-${kebab(foreground)}`)
    if (background) classes.push(`ansi-bg-${kebab(background)}`)
  }
  if (token.decorations.has('bold')) classes.push('ansi-bold')
  if (token.decorations.has('dim')) classes.push('ansi-dim')
  if (token.decorations.has('italic')) classes.push('ansi-italic')
  // One composite class: separate classes would each set text-decoration-line and overwrite one
  // another.
  const lines = [
    token.decorations.has('underline') && 'underline',
    token.decorations.has('strikethrough') && 'strike',
    token.decorations.has('overline') && 'overline',
  ].filter(Boolean)
  if (lines.length) classes.push(`ansi-deco-${lines.join('-')}`)
  return classes
}

// Splits one line into runs of text and the classes that style them. Each line is parsed on its
// own, so no colour carries from one line to the next. Neighbouring runs styled alike are merged.
export function ansiSegments(text: string): AnsiSegment[] {
  const segments: AnsiSegment[] = []
  for (const token of parseAnsiSequences(normalizeAnsi(text))) {
    const classes = tokenClasses(token)
    const last = segments.at(-1)
    if (last && last.classes.join(' ') === classes.join(' ')) {
      last.text += token.value
    } else {
      segments.push({ text: token.value, classes })
    }
  }
  return segments
}

/** A segment of a highlighted line: an ANSI segment, or the part of one a search matched. */
export interface HighlightedSegment extends AnsiSegment {
  hit: boolean
}

/**
 * Splits a line's segments at every case-insensitive match of the query, so a match keeps the
 * colour of the text it sits in, even when it spans two segments. Matched on the line's own text
 * with a literal pattern, so a query is never read as a regular expression and the offsets are the
 * text's own, whatever lower-casing would do to its length.
 */
export function highlightSegments(segments: AnsiSegment[], query: string): HighlightedSegment[] {
  const needle = query.trim()
  if (!needle) return segments.map((segment) => ({ ...segment, hit: false }))

  const plain = segments.map((segment) => segment.text).join('')
  const pattern = new RegExp(needle.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'), 'giu')
  const ranges = [...plain.matchAll(pattern)].map((match) => [match.index, match.index + match[0].length] as const)

  const out: HighlightedSegment[] = []
  let offset = 0
  for (const segment of segments) {
    const end = offset + segment.text.length
    let cursor = offset
    for (const [from, to] of ranges) {
      if (to <= cursor || from >= end) continue
      if (from > cursor) out.push({ text: plain.slice(cursor, from), classes: segment.classes, hit: false })
      const hitEnd = Math.min(to, end)
      out.push({ text: plain.slice(Math.max(from, cursor), hitEnd), classes: segment.classes, hit: true })
      cursor = hitEnd
    }
    if (cursor < end) out.push({ text: plain.slice(cursor, end), classes: segment.classes, hit: false })
    offset = end
  }

  return out
}
