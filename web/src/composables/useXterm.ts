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
import { useDebounceFn } from '@vueuse/core'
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

function cssVar(name: string): string {
  return getComputedStyle(document.documentElement).getPropertyValue(name).trim()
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

  onMounted(() => {
    term = new Terminal({ theme: buildTheme(), fontFamily: 'var(--font-mono)', cursorBlink: true })
    fitAddon = new FitAddon()
    term.loadAddon(fitAddon)
    if (el.value) term.open(el.value)
    fit()
    report()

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
  }

  return { size, write, reset, focus, stopObserving, dispose }
}
