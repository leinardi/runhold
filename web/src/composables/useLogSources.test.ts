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
import { containerKeys, type Container } from '@/api/containers'
import { ALL_LOG_SOURCES, useLogSources } from '@/composables/useLogSources'
import { makeContainer } from '@/test/fixtures'
import { makeQueryClient, mountWithQuery } from '@/test/mountQuery'

const api = vi.hoisted(() => ({
  listAllContainers: vi.fn(),
}))

vi.mock('@/api/containers', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/containers')>()),
  listAllContainers: api.listAllContainers,
}))

vi.mock('@/api/nodes', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/nodes')>()),
  listNodes: vi.fn().mockResolvedValue([{ nodeId: 'k3x9q2m7v5n8b4c6z1w0p5r7t', hostname: 'ch7' }]),
}))

vi.mock('@/api/agents', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/agents')>()),
  listAgents: vi.fn().mockResolvedValue([]),
}))

const GLOBAL_NODE = 'k3x9q2m7v5n8b4c6z1w0p5r7t'
const LONG_TASK = 'k1m9c7x8d4f2a6b3e5c0d1f2'
const REPLACED_TASK = 'p0q4r8s2t6u1v5w9x3y7z0a4'

function task(overrides: Partial<Container>): Container {
  return makeContainer({ serviceId: 'svc-1', ...overrides })
}

function listing(...items: Container[]) {
  return { items, total: items.length }
}

function mountSources(options: {
  enabled?: Ref<boolean> | boolean
  serviceId?: Ref<string | null> | string
  queryClient?: ReturnType<typeof makeQueryClient>
} = {}) {
  const queryClient = options.queryClient ?? makeQueryClient()
  let result!: ReturnType<typeof useLogSources>
  mountWithQuery(
    defineComponent({
      setup() {
        result = useLogSources({
          enabled: options.enabled ?? true,
          serviceId: options.serviceId ?? 'svc-1',
          title: 'web',
        })

        return () => null
      },
    }),
    { queryClient },
  )

  return { result, queryClient }
}

describe('useLogSources', () => {
  beforeEach(() => {
    api.listAllContainers.mockReset()
  })

  it('reads the service\'s own inventory', async () => {
    api.listAllContainers.mockResolvedValue(listing())
    mountSources()
    await flushPromises()

    expect(api.listAllContainers).toHaveBeenCalledWith({ serviceId: 'svc-1' }, expect.any(AbortSignal))
  })

  it('lists running tasks first, then by name, then the newest first', async () => {
    api.listAllContainers.mockResolvedValue(listing(
      task({ containerId: 'old', name: '/web.1.old', status: 'exited', createdAt: '2026-01-01T00:00:00Z' }),
      task({ containerId: 'r10', name: '/web.10.ccc', status: 'running' }),
      task({ containerId: 'r2', name: '/web.2.bbb', status: 'running' }),
      task({ containerId: 'same-older', name: '/web.3.same', status: 'exited', createdAt: '2026-01-01T00:00:00Z' }),
      task({ containerId: 'same-newer', name: '/web.3.same', status: 'exited', createdAt: '2026-02-01T00:00:00Z' }),
    ))
    const { result } = mountSources()
    await flushPromises()

    expect(result.sources.value.map((source) => source.value)).toEqual(['r2', 'r10', 'old', 'same-newer', 'same-older'])
  })

  it('labels a replicated, a global, a replaced and a stopped task by its container name', async () => {
    api.listAllContainers.mockResolvedValue(listing(
      task({ containerId: 'rep', name: `/web.1.${LONG_TASK}`, taskId: LONG_TASK }),
      task({ containerId: 'glob', name: `/web.${GLOBAL_NODE}.t2`, taskId: 't2' }),
      task({ containerId: 'gone', name: `/web.1.${REPLACED_TASK}`, taskId: REPLACED_TASK, status: 'exited' }),
      task({ containerId: 'dead', name: '/web.2.t4', taskId: 't4', status: 'dead' }),
    ))
    const { result } = mountSources()
    await flushPromises()

    expect(Object.fromEntries(result.sources.value.map((source) => [source.value, source.label]))).toEqual({
      rep: `web.1.${LONG_TASK.slice(0, 12)}`,
      glob: 'web.ch7.t2',
      gone: `web.1.${REPLACED_TASK.slice(0, 12)} · exited`,
      dead: 'web.2.t4 · dead',
    })
  })

  it.each([
    [0, false],
    [1, false],
    [2, true],
    [3, true],
  ])('shows the selector for %i tasks: %s', async (count, shown) => {
    api.listAllContainers.mockResolvedValue(listing(
      ...Array.from({ length: count }, (_, i) => task({ containerId: `c${i}`, name: `/web.${i + 1}.t${i}` })),
    ))
    const { result } = mountSources()
    await flushPromises()

    expect(result.showSelector.value).toBe(shown)
  })

  it('names the selection, and the aggregate by the service', async () => {
    api.listAllContainers.mockResolvedValue(listing(task({ containerId: 'c1', name: '/web.1.t1' })))
    const { result } = mountSources()
    await flushPromises()

    expect(result.selectedLabel.value).toBe('web')
    result.selected.value = 'c1'
    expect(result.selectedLabel.value).toBe('web.1.t1')
  })

  it('reads nothing while disabled or with no service', async () => {
    mountSources({ enabled: false })
    mountSources({ serviceId: ref(null) })
    await flushPromises()

    expect(api.listAllContainers).not.toHaveBeenCalled()
  })

  // A container target has no service, and its key is the unfiltered inventory the Containers page
  // caches: that list is not this target's tasks.
  it.each([
    ['with no service', { serviceId: ref(null) }],
    ['while disabled', { enabled: false, serviceId: ref(null) }],
  ])('offers no cached inventory as tasks %s', async (_, options) => {
    const queryClient = makeQueryClient()
    queryClient.setQueryData(containerKeys.inventory({}), listing(
      task({ containerId: 'a', name: '/other.1.a' }),
      task({ containerId: 'b', name: '/web.1.b' }),
    ))
    const { result } = mountSources({ ...options, queryClient })
    await flushPromises()

    expect(result.sources.value).toEqual([])
    expect(result.showSelector.value).toBe(false)
  })

  // The same key's loading state is the Containers page's fetch, not this target's: inheriting it
  // would show a disabled "All tasks" selector on a container's Logs tab.
  it.each([
    ['with no service', { serviceId: ref(null) }],
    ['while disabled', { enabled: false, serviceId: ref(null) }],
  ])('is not loading while another view fetches the inventory %s', async (_, options) => {
    const queryClient = makeQueryClient()
    void queryClient.prefetchQuery({
      queryKey: containerKeys.inventory({}),
      queryFn: () => new Promise<never>(() => {}),
    })
    const { result } = mountSources({ ...options, queryClient })
    await flushPromises()

    expect(queryClient.getQueryState(containerKeys.inventory({}))?.fetchStatus).toBe('fetching')
    expect(result.sourcesLoading.value).toBe(false)
  })

  it('falls back to all tasks when a refetch no longer lists the picked container', async () => {
    api.listAllContainers.mockResolvedValue(listing(
      task({ containerId: 'c1', name: '/web.1.t1' }),
      task({ containerId: 'c2', name: '/web.2.t2' }),
    ))
    const { result, queryClient } = mountSources()
    await flushPromises()
    result.selected.value = 'c2'

    api.listAllContainers.mockResolvedValue(listing(task({ containerId: 'c1', name: '/web.1.t1' })))
    // What the event stream does on inventory.updated.
    await queryClient.invalidateQueries({ queryKey: containerKeys.all })
    await flushPromises()

    expect(result.selected.value).toBe(ALL_LOG_SOURCES)
  })

  it('keeps the list and the selection when a refetch fails', async () => {
    api.listAllContainers.mockResolvedValue(listing(
      task({ containerId: 'c1', name: '/web.1.t1' }),
      task({ containerId: 'c2', name: '/web.2.t2' }),
    ))
    const { result, queryClient } = mountSources()
    await flushPromises()
    result.selected.value = 'c2'

    api.listAllContainers.mockRejectedValue(new Error('controller unreachable'))
    await queryClient.invalidateQueries({ queryKey: containerKeys.all })
    await flushPromises()

    expect(result.sources.value).toHaveLength(2)
    expect(result.selected.value).toBe('c2')
    expect(result.showSelector.value).toBe(true)
    expect(result.sourcesError.value).toBeNull()
  })

  it('reports a list it could not load, and shows no selector', async () => {
    api.listAllContainers.mockRejectedValue(new Error('controller unreachable'))
    const { result } = mountSources()
    await flushPromises()

    expect(result.sourcesError.value).toBe('controller unreachable')
    expect(result.showSelector.value).toBe(false)
    expect(result.sourcesLoading.value).toBe(false)
  })

  it('loads again on retry', async () => {
    api.listAllContainers.mockRejectedValueOnce(new Error('controller unreachable'))
    const { result } = mountSources()
    await flushPromises()

    api.listAllContainers.mockResolvedValue(listing(
      task({ containerId: 'c1', name: '/web.1.t1' }),
      task({ containerId: 'c2', name: '/web.2.t2' }),
    ))
    result.retrySources()
    await flushPromises()

    expect(api.listAllContainers).toHaveBeenCalledTimes(2)
    expect(result.sourcesError.value).toBeNull()
    expect(result.showSelector.value).toBe(true)
  })

  it('starts over on all tasks when the service changes', async () => {
    api.listAllContainers.mockResolvedValue(listing(task({ containerId: 'c1', name: '/web.1.t1' })))
    const serviceId = ref<string | null>('svc-1')
    const { result } = mountSources({ serviceId })
    await flushPromises()
    result.selected.value = 'c1'

    serviceId.value = 'svc-2'
    await flushPromises()

    expect(result.selected.value).toBe(ALL_LOG_SOURCES)
    expect(api.listAllContainers).toHaveBeenLastCalledWith({ serviceId: 'svc-2' }, expect.any(AbortSignal))
  })
})
