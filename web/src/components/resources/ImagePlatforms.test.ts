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
import ImagePlatforms from './ImagePlatforms.vue'
import { agentKeys } from '@/api/agents'
import { nodeKeys } from '@/api/nodes'
import { mountWithQuery } from '@/test/mountQuery'

function mountPlatforms(nodes: { nodeId: string, platform: string, digest: string }[]) {
  return mountWithQuery(ImagePlatforms, {
    props: { nodes },
    seedCache: (client) => {
      client.setQueryData(nodeKeys.list(), [{ nodeId: 'node-a1b2c3d4e5f6g7', hostname: 'ch7' }])
      client.setQueryData(agentKeys.list(), [])
    },
  })
}

describe('ImagePlatforms', () => {
  // QA-182: the expansion printed the raw node ID, where every other surface names the host.
  it('names each node by its hostname', async () => {
    const wrapper = mountPlatforms([{ nodeId: 'node-a1b2c3d4e5f6g7', platform: 'linux/amd64', digest: 'sha256:aaaa' }])
    await flushPromises()

    expect(wrapper.get('tbody td:nth-child(2)').text()).toBe('ch7')
  })

  // QA-182: one platform pulled at two digests on one node is two rows, and they were keyed alike.
  it('keys each entry apart when node and platform repeat', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {})
    const first = { nodeId: 'node-a1b2c3d4e5f6g7', platform: 'linux/amd64', digest: 'sha256:aaaa' }
    const wrapper = mountPlatforms([{ ...first, nodeId: 'node-2' }, { ...first, nodeId: 'node-3' }])
    await flushPromises()
    // Vue checks keys when it patches the unmatched middle of a list, not on its first render.
    await wrapper.setProps({ nodes: [first, { ...first, digest: 'sha256:bbbb' }] })

    expect(wrapper.findAll('tbody tr')).toHaveLength(2)
    expect(warn.mock.calls.flat().join(' ')).not.toContain('Duplicate keys')
    warn.mockRestore()
  })
})
