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

import { describe, it, expect, vi, beforeEach } from 'vitest'
import { ref } from 'vue'
import { useMutateWithFeedback } from './useMutateWithFeedback'

const mocks = await vi.hoisted(async () => {
  const { toastSpies } = await import('@/test/mocks')
  return { ...toastSpies(), invalidateQueries: vi.fn() }
})

vi.mock('@/composables/useToast', () => ({
  useToast: () => ({ success: mocks.success, error: mocks.error }),
}))

vi.mock('@tanstack/vue-query', () => ({
  useQueryClient: () => ({ invalidateQueries: mocks.invalidateQueries }),
}))

describe('useMutateWithFeedback', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('holds pending while the request is out, then reports success and refreshes the listed caches', async () => {
    const mutate = useMutateWithFeedback()
    const pending = ref(false)
    let resolve!: () => void
    const run = vi.fn(() => new Promise<void>((done) => { resolve = done }))

    const call = mutate({
      run,
      pending,
      success: () => 'restarted',
      successOptions: { actionLabel: 'View', actionTo: '/activity' },
      invalidate: () => [['services'], ['audit']],
      errorFallback: () => 'failed',
    })

    expect(pending.value).toBe(true)
    expect(mocks.success).not.toHaveBeenCalled()

    resolve()
    await call

    expect(pending.value).toBe(false)
    expect(mocks.success).toHaveBeenCalledWith('restarted', { actionLabel: 'View', actionTo: '/activity' })
    expect(mocks.invalidateQueries.mock.calls).toEqual([[{ queryKey: ['services'] }], [{ queryKey: ['audit'] }]])
    expect(mocks.error).not.toHaveBeenCalled()
  })

  it('passes the success message alone when the surface gives no toast options', async () => {
    await useMutateWithFeedback()({ run: async () => {}, success: () => 'stopped', errorFallback: () => 'failed' })

    expect(mocks.success).toHaveBeenCalledWith('stopped')
    expect(mocks.success.mock.calls[0]).toHaveLength(1)
  })

  it('runs the follow-up after the caches are refreshed', async () => {
    const order: string[] = []
    mocks.invalidateQueries.mockImplementation(() => { order.push('invalidate') })

    await useMutateWithFeedback()({
      run: async () => {},
      success: () => 'removed',
      invalidate: () => [['containers']],
      after: async () => { order.push('after') },
      errorFallback: () => 'failed',
    })

    expect(order).toEqual(['invalidate', 'after'])
    mocks.invalidateQueries.mockReset()
  })

  it('reports a failure with the fallback message, refreshes nothing, and clears pending without rethrowing', async () => {
    const pending = ref(false)
    const after = vi.fn()

    await expect(useMutateWithFeedback()({
      run: () => Promise.reject(new Error('boom')),
      pending,
      success: () => 'restarted',
      invalidate: () => [['services']],
      after,
      errorFallback: () => 'restart failed',
    })).resolves.toBeUndefined()

    expect(mocks.error).toHaveBeenCalledTimes(1)
    expect(mocks.success).not.toHaveBeenCalled()
    expect(mocks.invalidateQueries).not.toHaveBeenCalled()
    expect(after).not.toHaveBeenCalled()
    expect(pending.value).toBe(false)
  })
})
