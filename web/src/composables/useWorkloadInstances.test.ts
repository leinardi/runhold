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
import { defineComponent, ref, type Ref } from 'vue'
import { flushPromises } from '@vue/test-utils'
import { QueryClient } from '@tanstack/vue-query'
import { useWorkloadInstances } from '@/composables/useWorkloadInstances'
import type { Container } from '@/api/containers'
import type { ComposeIdentity, StandaloneIdentity } from '@/lib/workloadId'
import { makeContainer } from '@/test/fixtures'
import { makeQueryClient, mountWithQuery } from '@/test/mountQuery'

const api = vi.hoisted(() => ({
  listContainers: vi.fn(),
  getContainer: vi.fn(),
}))

vi.mock('@/api/containers', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/containers')>()),
  listContainers: api.listContainers,
  getContainer: api.getContainer,
}))

function container(overrides: Partial<Container> = {}): Container {
  return makeContainer({ name: '/media-web-1', nodeId: 'node-1', imageRef: 'nginx:1.27', ...overrides })
}

const composeIdentity: ComposeIdentity = {
  kind: 'compose',
  agentId: 'agent-1',
  project: 'media',
  service: 'web',
}

const standaloneIdentity: StandaloneIdentity = {
  kind: 'standalone',
  agentId: 'agent-1',
  containerId: 'ctr-solo',
}

type Identity = ComposeIdentity | StandaloneIdentity | null

function mountComposable(
  identity: Identity | Ref<Identity>,
  queryClient = makeQueryClient(),
) {
  let result!: ReturnType<typeof useWorkloadInstances>

  const wrapper = mountWithQuery(
    defineComponent({
      setup() {
        // Passed through as given — a plain value in most cases, a ref in the reactive one — which
        // is the adaptable input this composable accepts.
        result = useWorkloadInstances(identity)

        return () => null
      },
    }),
    { queryClient },
  )

  return { result, wrapper, queryClient }
}

beforeEach(() => {
  api.listContainers.mockReset().mockResolvedValue({ items: [container()], total: 1 })
  api.getContainer.mockReset().mockResolvedValue(container({ containerId: 'ctr-solo', name: '/solo' }))
})

describe('useWorkloadInstances', () => {
  // A Compose service is (agent, project, service). Asking for any part of it alone returns
  // another node's project or another project's service — containers that are not this workload's.
  it('reads a Compose workload from the whole identity', async () => {
    const { result } = mountComposable(composeIdentity)
    await flushPromises()

    expect(api.listContainers).toHaveBeenCalledWith(
      { agentId: 'agent-1', composeProject: 'media', composeService: 'web' },
      expect.anything(),
    )
    expect(result.instances.value.map((c) => c.containerId)).toEqual(['ctr-1'])
    expect(result.pending.value).toBe(false)
  })

  it('reads a standalone workload from its own container, not a list', async () => {
    const { result } = mountComposable(standaloneIdentity)
    await flushPromises()

    expect(api.getContainer).toHaveBeenCalledWith('ctr-solo', expect.anything())
    expect(api.listContainers).not.toHaveBeenCalled()
    expect(result.instances.value.map((c) => c.containerId)).toEqual(['ctr-solo'])
  })

  it('carries every backing container of a Compose workload', async () => {
    api.listContainers.mockResolvedValue({
      items: [container(), container({ containerId: 'ctr-2', name: '/media-web-2' })],
      total: 2,
    })

    const { result } = mountComposable(composeIdentity)
    await flushPromises()

    expect(result.instances.value.map((c) => c.containerId)).toEqual(['ctr-1', 'ctr-2'])
  })

  // QA-105: a `docker compose run` container shares the service's labels without being one of its
  // instances. It is left out of the list the page shows and of the re-read a run compares against.
  it('leaves a one-off out of the instances and out of a refresh', async () => {
    api.listContainers.mockResolvedValue({
      items: [
        container(),
        container({ containerId: 'ctr-run', name: '/media-web-run-1a2b', labels: { 'com.docker.compose.oneoff': 'True' } }),
      ],
      total: 2,
    })

    const { result } = mountComposable(composeIdentity)
    await flushPromises()

    expect(result.instances.value.map((c) => c.containerId)).toEqual(['ctr-1'])
    expect((await result.refresh()).map((c) => c.containerId)).toEqual(['ctr-1'])
  })

  // A Swarm workload has no backing-container list. Neither query may run for it, and nothing may
  // report a list as on its way that no request will ever answer.
  it('fetches nothing and reports nothing pending without an identity', async () => {
    const { result } = mountComposable(null)
    await flushPromises()

    expect(api.listContainers).not.toHaveBeenCalled()
    expect(api.getContainer).not.toHaveBeenCalled()
    expect(result.instances.value).toEqual([])
    expect(result.pending.value).toBe(false)
  })

  it('follows a reactive identity from one workload to another', async () => {
    const identity = ref<Identity>(null)
    const { result } = mountComposable(identity)
    await flushPromises()

    identity.value = standaloneIdentity
    await flushPromises()

    expect(result.instances.value.map((c) => c.containerId)).toEqual(['ctr-solo'])

    identity.value = composeIdentity
    await flushPromises()

    expect(result.instances.value.map((c) => c.containerId)).toEqual(['ctr-1'])
  })

  describe('refresh', () => {
    // A multi-instance run has to be able to say which instances appeared or disappeared while it
    // was working, so this re-reads the server rather than returning what the cache already holds.
    it('re-reads a Compose workload from the server', async () => {
      const { result } = mountComposable(composeIdentity)
      await flushPromises()
      api.listContainers.mockResolvedValue({
        items: [container({ containerId: 'ctr-9', name: '/media-web-9' })],
        total: 1,
      })

      await expect(result.refresh()).resolves.toEqual([
        expect.objectContaining({ containerId: 'ctr-9' }),
      ])
      expect(api.listContainers).toHaveBeenLastCalledWith({
        agentId: 'agent-1',
        composeProject: 'media',
        composeService: 'web',
      })
    })

    it('re-reads a standalone workload as a one-element list', async () => {
      const { result } = mountComposable(standaloneIdentity)
      await flushPromises()

      await expect(result.refresh()).resolves.toEqual([
        expect.objectContaining({ containerId: 'ctr-solo' }),
      ])
      expect(api.getContainer).toHaveBeenLastCalledWith('ctr-solo')
    })

    it('asks for nothing without an identity', async () => {
      const { result } = mountComposable(null)

      await expect(result.refresh()).resolves.toEqual([])
      expect(api.listContainers).not.toHaveBeenCalled()
      expect(api.getContainer).not.toHaveBeenCalled()
    })
  })

  // Two consumers of the same workload — the page's action bar and its section grid — read one
  // cache entry rather than each fetching their own. Whether a second fetch happens is the query
  // client's staleness call, not this composable's, so the point pinned here is the shared key:
  // with the entry fresh, the second consumer is served from it.
  it('shares one cache entry between consumers of the same workload', async () => {
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false, staleTime: Infinity } },
    })

    mountComposable(composeIdentity, queryClient)
    await flushPromises()

    const { result } = mountComposable(composeIdentity, queryClient)
    await flushPromises()

    expect(result.instances.value.map((c) => c.containerId)).toEqual(['ctr-1'])
    expect(api.listContainers).toHaveBeenCalledTimes(1)
  })
})
