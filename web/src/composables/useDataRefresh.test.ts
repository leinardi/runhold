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


import { defineComponent, h } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { useQuery } from '@tanstack/vue-query'
import { ApiError } from '@/api/errors'
import { makeQueryClient, mountWithQuery } from '@/test/mountQuery'
import { useDataRefresh } from './useDataRefresh'

const toast = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn(), info: vi.fn(), warning: vi.fn() }))
vi.mock('@/composables/useToast', () => ({ useToast: () => toast }))

const read = vi.fn<() => Promise<string>>()

// One active read, and the refresh under test.
const Harness = defineComponent({
  setup(_, { expose }) {
    useQuery({ queryKey: ['harness'], queryFn: () => read() })
    const refresh = useDataRefresh()
    expose(refresh)
    return () => h('span', refresh.freshness.value ?? 'never')
  },
})

const unauthorized = () => new ApiError(401, 'unauthenticated', 'Sign-in required')

function mountHarness() {
  return mountWithQuery(Harness, { queryClient: makeQueryClient() })
}

type Exposed = ReturnType<typeof useDataRefresh>

describe('useDataRefresh, QA-166', () => {
  beforeEach(() => {
    read.mockReset()
    Object.values(toast).forEach(spy => spy.mockReset())
  })
  afterEach(() => vi.useRealTimers())

  it('has no freshness while nothing has loaded', async () => {
    read.mockRejectedValue(unauthorized())
    const wrapper = mountHarness()
    await flushPromises()

    expect(wrapper.text()).toBe('never')
  })

  it('starts its freshness at the first read that succeeds', async () => {
    read.mockResolvedValue('ok')
    const wrapper = mountHarness()
    await flushPromises()

    expect(wrapper.text()).toBe('just now')
  })

  it('reports a refresh whose every read failed as failed, and keeps no freshness', async () => {
    read.mockRejectedValue(unauthorized())
    const wrapper = mountHarness()
    await flushPromises()

    await (wrapper.vm as unknown as Exposed).refresh()
    await flushPromises()

    expect(toast.success).not.toHaveBeenCalled()
    expect(toast.error).toHaveBeenCalledWith('Refresh failed', { description: '1 of 1 reads failed: Sign-in required' })
    expect(wrapper.text()).toBe('never')
  })

  it('keeps the age of the data when a later refresh fails', async () => {
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date('2026-11-29T10:00:00Z'))
    read.mockResolvedValueOnce('ok')
    const wrapper = mountHarness()
    await flushPromises()

    vi.setSystemTime(new Date('2026-11-29T10:10:00Z'))
    read.mockRejectedValue(unauthorized())
    await (wrapper.vm as unknown as Exposed).refresh()
    await flushPromises()
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()

    expect(toast.error).toHaveBeenCalledOnce()
    expect(wrapper.text()).toBe('10m ago')
  })

  it('says the data is in sync when every read succeeded', async () => {
    read.mockResolvedValue('ok')
    const wrapper = mountHarness()
    await flushPromises()

    await (wrapper.vm as unknown as Exposed).refresh()
    await flushPromises()

    expect(toast.error).not.toHaveBeenCalled()
    expect(toast.success).toHaveBeenCalledWith('Data refreshed', { description: 'In sync with the controller.' })
    expect(wrapper.text()).toBe('just now')
  })
})
