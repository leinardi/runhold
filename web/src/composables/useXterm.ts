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

import { onMounted, type Ref } from 'vue'
import { useDebounceFn, useEventListener } from '@vueuse/core'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'

export interface XtermOptions {
  /** Every chunk the terminal produces: keystrokes, pastes, the soft keyboard. */
  onData: (data: string) => void
  /**
   * Called when the terminal's size in columns or rows changed, once it has held still for
   * REPORT_SETTLE_MS. The first fit on mount reports at once.
   */
  onResize: (cols: number, rows: number) => void
}

// Every reported size reaches the process as a SIGWINCH, and BusyBox ash answers each one by
// printing a fresh prompt on a new line. Dragging a window edge crosses many cell sizes, so
// reporting each fit would leave a column of prompts behind; only the size the drag settles on is
// sent. The terminal itself still refits on every step.
const REPORT_SETTLE_MS = 150

// A terminal line is denser than prose: the tight token keeps box-drawing and full-screen programs
// close to how a native terminal draws them.
const LINE_HEIGHT_TOKEN = '--lh-tight'

// What xterm falls back to when a token is unset (a test document has no stylesheet). xterm would
// otherwise take NaN for a size and draw nothing.
const FALLBACK_FONT_FAMILY = 'monospace'
const FALLBACK_FONT_SIZE = 13
const FALLBACK_LINE_HEIGHT = 1.15

function cssVar(name: string): string {
  return getComputedStyle(document.documentElement).getPropertyValue(name).trim()
}

function cssNumber(name: string, fallback: number): number {
  const value = Number.parseFloat(cssVar(name))

  return Number.isFinite(value) && value > 0 ? value : fallback
}

// xterm draws on a canvas and measures its cell from the family it is given; it does not resolve
// CSS, so a var() reaches it as a family name nobody has and the cell is measured in the browser's
// default font. Every value is resolved from the tokens before it is handed over.
function buildFont() {
  return {
    fontFamily: cssVar('--font-mono') || FALLBACK_FONT_FAMILY,
    fontSize: cssNumber('--text-sm', FALLBACK_FONT_SIZE),
    lineHeight: cssNumber(LINE_HEIGHT_TOKEN, FALLBACK_LINE_HEIGHT),
  }
}

function buildTheme() {
  return {
    background: cssVar('--term-bg'),
    foreground: cssVar('--term-fg'),
    cursor: cssVar('--primary'),
    selectionBackground: cssVar('--border-default'),
  }
}

/**
 * The xterm.js instance behind a terminal element: created on mount with the theme read from the
 * design tokens, fitted to the element and refitted whenever the element resizes, reporting a new
 * size once it settles. The caller owns teardown and calls dispose() when it is done, so it decides
 * where in its own unmount the terminal goes away.
 */
export function useXterm(el: Ref<HTMLElement | null>, options: XtermOptions) {
  let term: Terminal | null = null
  let fitAddon: FitAddon | null = null
  let resizeObserver: ResizeObserver | null = null
  let lastCols = 0
  let lastRows = 0
  let reportedCols = 0
  let reportedRows = 0

  function fit() {
    if (!term || !fitAddon) return
    fitAddon.fit()
    lastCols = term.cols
    lastRows = term.rows
  }

  function report() {
    if (lastCols === reportedCols && lastRows === reportedRows) return
    reportedCols = lastCols
    reportedRows = lastRows
    options.onResize(reportedCols, reportedRows)
  }

  const reportSettled = useDebounceFn(report, REPORT_SETTLE_MS)

  // The web font is usually still loading when the terminal opens, so the first cell is measured in
  // a fallback face and the grid is the wrong size once the real one arrives. When it has loaded,
  // the family is set again so xterm measures it anew — through another value first, because
  // setting an option to the value it already holds changes nothing — and the grid is refitted.
  function remeasure(fontFamily: string) {
    if (!term) return
    term.options.fontFamily = FALLBACK_FONT_FAMILY
    term.options.fontFamily = fontFamily
    fit()
    void reportSettled()
  }

  function remeasureWhenFontLoads({ fontSize, fontFamily }: ReturnType<typeof buildFont>) {
    void document.fonts?.load(`${fontSize}px ${fontFamily}`).then(() => remeasure(fontFamily), () => undefined)
  }

  // The family's Central European and Cyrillic files load only once the output holds such a letter.
  // xterm keeps the width each letter had before, so every column after it is off until it measures
  // again.
  useEventListener(() => document.fonts, 'loadingdone', ({ fontfaces }: FontFaceSetLoadEvent) => {
    const { fontFamily } = buildFont()
    if (fontfaces.some(face => fontFamily.includes(face.family.replaceAll('"', '')))) remeasure(fontFamily)
  })

  onMounted(() => {
    const font = buildFont()
    term = new Terminal({ theme: buildTheme(), ...font, cursorBlink: true })
    fitAddon = new FitAddon()
    term.loadAddon(fitAddon)
    if (el.value) term.open(el.value)
    fit()
    report()
    remeasureWhenFontLoads(font)

    term.onData((data) => {
      options.onData(data)
    })

    resizeObserver = new ResizeObserver(() => {
      fit()
      void reportSettled()
    })
    if (el.value) resizeObserver.observe(el.value)
  })

  /** The last fitted size, [0, 0] before the first fit. */
  function size(): { cols: number; rows: number } {
    return { cols: lastCols, rows: lastRows }
  }

  function write(data: string | Uint8Array) {
    term?.write(data)
  }

  function reset() {
    term?.reset()
  }

  function focus() {
    term?.focus()
  }

  /** Stops following the element's size. */
  function stopObserving() {
    resizeObserver?.disconnect()
    reportSettled.cancel()
  }

  function dispose() {
    term?.dispose()
    term = null
  }

  return { size, write, reset, focus, stopObserving, dispose }
}
