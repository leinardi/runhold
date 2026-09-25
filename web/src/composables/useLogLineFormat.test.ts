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
import { ref } from 'vue'
import { plainLogText, useLogLineFormat } from './useLogLineFormat'

const task = 'abcdefghijklmnopqrstuvwxy'

describe('useLogLineFormat', () => {
  it('leaves an unattributed line as it was', () => {
    const { formatLogLine } = useLogLineFormat({ title: 'web', showTimestamps: true })

    expect(formatLogLine({ line: 'hello', stream: 'stdout', ts: '2026-01-01T00:00:00Z' }))
      .toBe('2026-01-01T00:00:00Z [stdout] hello')
    expect(formatLogLine({ line: 'bare' })).toBe('bare')
  })

  it('prefixes a replica task line with its service, slot and node', () => {
    const { formatLogLine } = useLogLineFormat({ title: 'rhlab_web', showTimestamps: false })

    expect(formatLogLine({ line: 'ready', stream: 'stdout', task, slot: 2, node: 'worker-1', ts: 'ignored' }))
      .toBe('rhlab_web.2@worker-1 | [stdout] ready')
  })

  it('names a task with no slot by its short ID', () => {
    const { formatLogLine } = useLogLineFormat({ title: 'agent', showTimestamps: false })

    expect(formatLogLine({ line: 'up', task, node: 'manager' })).toBe('agent.abcdefghijkl@manager | up')
  })

  it('omits the node when the line has none', () => {
    const { formatLogLine } = useLogLineFormat({ title: 'web', showTimestamps: false })

    expect(formatLogLine({ line: 'up', task, slot: 1 })).toBe('web.1 | up')
  })

  it('follows the timestamps switch as it changes', () => {
    const showTimestamps = ref(true)
    const { formatLogLine } = useLogLineFormat({ title: 'web', showTimestamps })
    const line = { line: 'x', ts: '2026-01-01T00:00:00Z', task, slot: 1, node: 'n1' }

    expect(formatLogLine(line)).toBe('web.1@n1 | 2026-01-01T00:00:00Z x')
    showTimestamps.value = false
    expect(formatLogLine(line)).toBe('web.1@n1 | x')
  })

  it('formats the line without its escapes, for search and download', () => {
    const { formatLogLine } = useLogLineFormat({ title: 'web', showTimestamps: true })

    expect(formatLogLine({ line: 'status=\u001b[32m200\u001b[0m', stream: 'stdout', ts: '2026-01-01T00:00:00Z' }))
      .toBe('2026-01-01T00:00:00Z [stdout] status=200')
    expect(formatLogLine({ line: '\u001b]0;title\u0007\u009b1;31mERROR\u001b[m refused', task, slot: 3, node: 'n1' }))
      .toBe('web.3@n1 | ERROR refused')
  })

  it('gives the prefix alone, which the Logs tab shows before the coloured line', () => {
    const { formatLogLinePrefix } = useLogLineFormat({ title: 'rhlab_web', showTimestamps: true })

    expect(formatLogLinePrefix({ line: '\u001b[31mred', stream: 'stderr', ts: '2026-01-01T00:00:00Z', task, slot: 2, node: 'w1' }))
      .toBe('rhlab_web.2@w1 | 2026-01-01T00:00:00Z [stderr] ')
    expect(formatLogLinePrefix({ line: 'bare' })).toBe('')
  })

  it('strips each line once', () => {
    const line = { line: '\u001b[32mok\u001b[0m' }

    expect(plainLogText(line)).toBe('ok')
    line.line = 'changed'
    expect(plainLogText(line)).toBe('ok')
    expect(plainLogText({ line: 'changed' })).toBe('changed')
  })
})
