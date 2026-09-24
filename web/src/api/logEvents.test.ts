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

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

type LogEvents = typeof import('./logEvents')

// The buffer is module state, so each test gets a fresh module.
async function freshModule(): Promise<LogEvents> {
  vi.resetModules()
  return import('./logEvents')
}

function line(text: string) {
  return { line: text }
}

describe('log stream pending buffer', () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date('2026-06-03T14:00:00Z'))
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('delivers frames that arrived before the page subscribed, then the end', async () => {
    const events = await freshModule()
    events.dispatchLogChunk('s1', [line('first')])
    events.dispatchLogChunk('s1', [line('second')])
    events.dispatchLogEnd('s1', { reason: 'eof' })

    const onLines = vi.fn()
    const onEnd = vi.fn()
    events.subscribeLogStream('s1', onLines, onEnd)
    await Promise.resolve()

    expect(onLines).toHaveBeenCalledWith([line('first'), line('second')])
    expect(onEnd).toHaveBeenCalledWith({ reason: 'eof' })
  })

  it('delivers held frames only once', async () => {
    const events = await freshModule()
    events.dispatchLogChunk('s1', [line('early')])

    const first = vi.fn()
    events.subscribeLogStream('s1', first, vi.fn())
    await Promise.resolve()

    const second = vi.fn()
    events.subscribeLogStream('s1', second, vi.fn())
    await Promise.resolve()

    expect(first).toHaveBeenCalledTimes(1)
    expect(second).not.toHaveBeenCalled()
  })

  it('forgets frames older than five seconds', async () => {
    const events = await freshModule()
    events.dispatchLogChunk('s1', [line('stale')])

    vi.setSystemTime(new Date('2026-06-03T14:00:05Z'))

    const onLines = vi.fn()
    events.subscribeLogStream('s1', onLines, vi.fn())
    await Promise.resolve()

    expect(onLines).not.toHaveBeenCalled()
  })

  // Every browser receives every stream's frames; a flood of other people's streams must not push
  // out the one this page is about to subscribe to more than the bound says, nor grow without end.
  it('evicts the oldest streams under a flood from unrelated ones', async () => {
    const events = await freshModule()
    events.dispatchLogChunk('mine', [line('early')])

    for (let i = 0; i < 16; i++) events.dispatchLogChunk(`other-${i}`, [line('noise')])

    const onLines = vi.fn()
    events.subscribeLogStream('mine', onLines, vi.fn())
    await Promise.resolve()

    // Seventeen streams against a bound of sixteen: the oldest, "mine", was the one to go.
    expect(onLines).not.toHaveBeenCalled()

    const newest = vi.fn()
    events.subscribeLogStream('other-15', newest, vi.fn())
    await Promise.resolve()
    expect(newest).toHaveBeenCalledWith([line('noise')])
  })

  it('bounds one stream to its newest lines', async () => {
    const events = await freshModule()
    const flood = Array.from({ length: 2500 }, (_, i) => line(`line ${i}`))
    events.dispatchLogChunk('s1', flood)

    const onLines = vi.fn()
    events.subscribeLogStream('s1', onLines, vi.fn())
    await Promise.resolve()

    const delivered = onLines.mock.calls[0][0] as Array<{ line: string }>
    expect(delivered).toHaveLength(2000)
    expect(delivered.at(-1)?.line).toBe('line 2499')
  })

  it('bounds held bytes across streams', async () => {
    const events = await freshModule()
    const big = 'x'.repeat(100 * 1024)
    events.dispatchLogChunk('a', [line(big)])
    events.dispatchLogChunk('b', [line(big)])
    events.dispatchLogChunk('c', [line(big)])

    const onA = vi.fn()
    const onC = vi.fn()
    events.subscribeLogStream('a', onA, vi.fn())
    events.subscribeLogStream('c', onC, vi.fn())
    await Promise.resolve()

    expect(onA).not.toHaveBeenCalled()
    expect(onC).toHaveBeenCalled()
  })

  // A service line carries its task and node as well as its text. Counting the text alone, 1500
  // one-character lines would weigh 1500 bytes and all be held; with a 253-character hostname
  // each, they are far over the byte bound, and the oldest must go.
  it('counts attribution toward the held-bytes bound', async () => {
    const events = await freshModule()
    const pendingMaxBytes = 256 * 1024
    const node = 'n'.repeat(253)
    const lines = Array.from({ length: 1500 }, (_, idx) => ({
      line: 'x',
      stream: 'stdout',
      ts: '2026-06-03T14:00:00.000000000Z',
      task: `${String(idx).padStart(4, '0')}aaaaaaaaaaaaaaaaaaaaa`,
      slot: 1,
      node,
    }))
    events.dispatchLogChunk('svc', lines)

    const onLines = vi.fn()
    events.subscribeLogStream('svc', onLines, vi.fn())
    await Promise.resolve()

    const delivered = onLines.mock.calls[0]?.[0] as typeof lines
    const heldBytes = delivered.reduce(
      (sum, held) => sum + held.line.length + held.task.length + held.node.length + held.ts.length + held.stream.length,
      0,
    )
    expect(delivered.length).toBeLessThan(lines.length)
    expect(heldBytes).toBeLessThanOrEqual(pendingMaxBytes)
    expect(delivered.at(-1)).toEqual(lines.at(-1))
  })

  it('delivers straight to a subscribed stream without holding anything', async () => {
    const events = await freshModule()
    const onLines = vi.fn()
    const unsubscribe = events.subscribeLogStream('s1', onLines, vi.fn())

    events.dispatchLogChunk('s1', [line('live')])
    expect(onLines).toHaveBeenCalledWith([line('live')])

    unsubscribe()
    events.dispatchLogChunk('s1', [line('after')])

    const later = vi.fn()
    events.subscribeLogStream('s1', later, vi.fn())
    await Promise.resolve()
    expect(later).toHaveBeenCalledWith([line('after')])
  })
})
