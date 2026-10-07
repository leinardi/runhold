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
import { describe, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import SignalStack from './SignalStack.vue'
import { nodeKeys } from '@/api/nodes'
import { makeNode } from '@/test/fixtures'
import { mountWithQuery } from '@/test/mountQuery'

const routerMocks = vi.hoisted(() => ({ push: vi.fn() }))

vi.mock('vue-router', () => ({
  useRouter: () => routerMocks,
}))

describe('SignalStack', () => {
  it('leads an agent-offline banner with the last contact and links to the node', async () => {
    const lastSeenAt = new Date(Date.now() - 6 * 60_000).toISOString()
    const wrapper = mountWithQuery(SignalStack, {
      props: { signals: [{ variant: 'warn', title: 'Offline.', body: 'Stale.', node: 'helios' }] },
      seedCache: (client) => client.setQueryData(nodeKeys.list(), [makeNode({ nodeId: 'n-helios', hostname: 'helios', lastSeenAt })]),
    })
    await flushPromises()

    expect(wrapper.find('.sb').text()).toBe('Last contact 6m ago. Stale.')
    const viewNode = wrapper.find('.sa button')
    expect(viewNode.text()).toBe('View node')
    await viewNode.trigger('click')
    expect(routerMocks.push).toHaveBeenCalledWith({ name: 'node-detail', params: { nodeId: 'n-helios' } })
  })

  it('renders nothing without signals', () => {
    expect(mountWithQuery(SignalStack, { props: { signals: [] } }).find('.signal-stack').exists()).toBe(false)
  })
})
