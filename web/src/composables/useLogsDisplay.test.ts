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

import { describe, it, expect } from 'vitest'
import { defineComponent } from 'vue'
import { useLogsDisplay } from '@/composables/useLogsDisplay'
import { mountWithI18n } from '@/test/mount'

function mountComposable() {
  let result!: ReturnType<typeof useLogsDisplay>
  mountWithI18n(defineComponent({
    setup() {
      result = useLogsDisplay({ title: 'web' })
      return () => null
    },
  }))
  return result
}

describe('useLogsDisplay', () => {
  // Two identical lines are still two lines, and each keeps its key whatever is around it.
  it('numbers every line on arrival, identical ones included', () => {
    const display = mountComposable()

    display.appendLines([{ line: 'same', ts: 't' }, { line: 'same', ts: 't' }])
    display.appendLines([{ line: 'next' }])

    expect(display.shownLines.value.map((shown) => shown.seq)).toEqual([0, 1, 2])
  })

  it('keeps a line its number when the cap and the search change what is shown', () => {
    const display = mountComposable()
    display.lineCap.value = '100'
    display.appendLines(Array.from({ length: 101 }, (_, idx) => ({ line: `line ${idx}` })))

    expect(display.shownLines.value[0]!.seq).toBe(1)
    expect(display.truncated.value).toBe(true)

    display.search.value = 'line 100'
    expect(display.shownLines.value.map((shown) => shown.seq)).toEqual([100])
  })

  // QA-140: a service's logs interleave its tasks' chunks; the view is one timeline, and the cap
  // keeps the newest lines by time.
  it('merges interleaved chunks by time, and caps the merged lines', () => {
    const display = mountComposable()
    display.lineCap.value = '3'
    display.appendLines([{ line: 'task1 a', ts: '2026-11-29T10:00:01Z' }, { line: 'task1 b', ts: '2026-11-29T10:00:04Z' }])
    display.appendLines([{ line: 'task2 a', ts: '2026-11-29T10:00:00Z' }, { line: 'task2 b', ts: '2026-11-29T10:00:03Z' }])

    expect(display.shownLines.value.map((shown) => shown.line.line)).toEqual(['task1 a', 'task2 b', 'task1 b'])
  })

  // A restarted stream's lines must never take the keys of the ones they replaced.
  it('never reuses a number after the lines are cleared', () => {
    const display = mountComposable()
    display.appendLines([{ line: 'a' }])
    display.clearLines()
    display.appendLines([{ line: 'b' }])

    expect(display.shownLines.value.map((shown) => shown.seq)).toEqual([1])
  })

  // QA-117: the filter is unchanged. It searches the text the line is shown and downloaded as, so a
  // match in the stream prefix keeps the line, and LogsBody marks it there; what the prefix reads is
  // exactly what the body renders before the line.
  it('keeps a line whose only match is its prefix, and renders that prefix', () => {
    const display = mountComposable()
    display.appendLines([{ line: 'hello', stream: 'stderr' }, { line: 'world', stream: 'stdout' }])

    display.search.value = 'stderr'

    expect(display.shownLines.value.map((shown) => shown.line.line)).toEqual(['hello'])
    expect(display.formatLogLinePrefix(display.shownLines.value[0]!.line)).toContain('stderr')
  })

  // QA-119: the note counts lines; the cap label is for the header, and reads "all lines" there.
  it('labels the all-lines cap and reports no truncation for it', () => {
    const display = mountComposable()
    display.lineCap.value = 'all'
    display.appendLines(Array.from({ length: 5000 }, (_, idx) => ({ line: `l${idx}` })))

    expect(display.capLabel.value).toBe('all lines')
    expect(display.truncated.value).toBe(false)
  })
})
