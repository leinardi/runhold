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
import { effectScope } from 'vue'
import { useTerminalRetry } from './useTerminalRetry'

describe('useTerminalRetry', () => {
  beforeEach(() => {
    vi.useFakeTimers()
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('spends three doubling attempts and then reports the budget exhausted', () => {
    const retry = useTerminalRetry()
    const run = vi.fn()

    for (const delay of [1000, 2000, 4000]) {
      expect(retry.exhausted()).toBe(false)
      retry.schedule(() => true, run)
      vi.advanceTimersByTime(delay - 1)
      const before = run.mock.calls.length
      vi.advanceTimersByTime(1)
      expect(run).toHaveBeenCalledTimes(before + 1)
    }

    expect(retry.exhausted()).toBe(true)
  })

  it('skips the run when the guard says the attempt is stale, still spending it', () => {
    const retry = useTerminalRetry()
    const run = vi.fn()

    retry.schedule(() => false, run)
    vi.advanceTimersByTime(1000)

    expect(run).not.toHaveBeenCalled()
    retry.schedule(() => true, run)
    vi.advanceTimersByTime(1999)
    expect(run).not.toHaveBeenCalled()
    vi.advanceTimersByTime(1)
    expect(run).toHaveBeenCalledOnce()
  })

  it('clears a pending retry without refilling the budget', () => {
    const retry = useTerminalRetry()
    const run = vi.fn()

    retry.schedule(() => true, run)
    retry.schedule(() => true, run)
    retry.clearRetryTimer()
    retry.schedule(() => true, run)
    retry.clearRetryTimer()
    vi.advanceTimersByTime(1000)

    expect(retry.exhausted()).toBe(true)
  })

  it('refills the budget on cancel or an explicit reset', () => {
    const retry = useTerminalRetry()
    const run = vi.fn()

    for (let i = 0; i < 3; i++) retry.schedule(() => true, run)
    retry.cancelRetries()
    expect(retry.exhausted()).toBe(false)

    for (let i = 0; i < 3; i++) retry.schedule(() => true, run)
    retry.clearRetryTimer()
    retry.resetAttempts()
    expect(retry.exhausted()).toBe(false)
  })

  it('cancels a pending retry when its scope is disposed', () => {
    const scope = effectScope()
    const run = vi.fn()
    const retry = scope.run(() => useTerminalRetry())!

    retry.schedule(() => true, run)
    scope.stop()
    vi.advanceTimersByTime(10_000)

    expect(run).not.toHaveBeenCalled()
    expect(retry.exhausted()).toBe(false)
  })
})
