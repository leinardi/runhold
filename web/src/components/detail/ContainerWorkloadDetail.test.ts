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
import { mount, flushPromises } from '@vue/test-utils'
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query'
import ContainerWorkloadDetail from './ContainerWorkloadDetail.vue'
import InstancesSection from './InstancesSection.vue'
import { makeTestI18n } from '@/test/i18n'
import type { Container } from '@/api/containers'
import type { Workload } from '@/api/workloads'
import type { ComposeIdentity, StandaloneIdentity } from '@/lib/workloadId'

const routerMocks = vi.hoisted(() => ({ push: vi.fn() }))

vi.mock('vue-router', () => ({
  useRouter: () => routerMocks,
}))

const api = vi.hoisted(() => ({
  listContainers: vi.fn(),
  getContainer: vi.fn(),
  inspectContainer: vi.fn(),
  listAuditEvents: vi.fn(),
}))

vi.mock('@/api/containers', () => ({
  containerKeys: {
    all: ['containers'],
    list: (params?: unknown) => ['containers', 'list', params ?? {}],
    detail: (id: string) => ['containers', 'detail', id],
  },
  listContainers: api.listContainers,
  getContainer: api.getContainer,
  inspectContainer: api.inspectContainer,
}))

vi.mock('@/api/audit', () => ({
  auditKeys: { all: ['audit'], list: (params?: unknown) => ['audit', 'list', params ?? {}] },
  listAuditEvents: api.listAuditEvents,
}))

// NodeChip resolves hostnames through a query of its own; nothing here provides one.
vi.mock('@/composables/useNodeHostname', () => ({
  useNodeHostname: (id: () => string | null | undefined) => ({
    hostname: { value: id() ?? null },
  }),
}))

function container(overrides: Partial<Container> = {}): Container {
  return {
    containerId: 'ctr-1',
    name: '/media-web-1',
    agentId: 'agent-1',
    nodeId: 'node-1',
    imageRef: 'nginx:1.27',
    status: 'running',
    restartCount: 0,
    collectedAt: '2026-01-01T00:00:00Z',
    ...overrides,
  } as Container
}

function workload(overrides: Partial<Workload> = {}): Workload {
  return {
    id: 'cmp_abc',
    type: 'compose',
    name: 'web',
    project: 'media',
    status: 'running',
    imageRef: 'nginx:1.27',
    imageState: 'uniform',
    flags: [],
    nodes: ['worker-alpha-01'],
    agentIds: ['agent-1'],
    stale: false,
    protected: false,
    ...overrides,
  } as Workload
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

function mountDetail(
  identity: ComposeIdentity | StandaloneIdentity = composeIdentity,
  wl: Workload = workload(),
) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })

  return mount(ContainerWorkloadDetail, {
    props: { workload: wl, identity, blocked: false },
    global: {
      stubs: {
        LogsSupport: true, ChipList: true, PortsTable: true, NetworksTable: true,
        MountsTable: true, InstancesSection: true,
      },
      plugins: [makeTestI18n(), [VueQueryPlugin, { queryClient }]],
    },
  })
}

beforeEach(() => {
  routerMocks.push.mockReset()
  api.listContainers.mockReset().mockResolvedValue({ items: [container()], total: 1 })
  api.getContainer.mockReset().mockResolvedValue(container({ containerId: 'ctr-solo', name: '/solo' }))
  api.inspectContainer.mockReset().mockResolvedValue({})
  api.listAuditEvents.mockReset().mockResolvedValue({ events: [], total: 0 })
})

describe('ContainerWorkloadDetail instance sourcing', () => {
  // A Compose service is (agent, project, service). Asking for any part of it alone returns
  // another node's project or another project's service — instances that are not this workload's.
  it('asks the server for the whole Compose identity', async () => {
    mountDetail()
    await flushPromises()

    expect(api.listContainers).toHaveBeenCalledWith(
      { agentId: 'agent-1', composeProject: 'media', composeService: 'web' },
      expect.anything(),
    )
  })

  it('reads a standalone workload from its own container, not a list', async () => {
    mountDetail(standaloneIdentity)
    await flushPromises()

    expect(api.getContainer).toHaveBeenCalledWith('ctr-solo', expect.anything())
    expect(api.listContainers).not.toHaveBeenCalled()
  })

  it('hands every backing container to the instances section', async () => {
    api.listContainers.mockResolvedValue({
      items: [container(), container({ containerId: 'ctr-2', name: '/media-web-2' })],
      total: 2,
    })

    const wrapper = mountDetail()
    await flushPromises()

    const section = wrapper.findComponent(InstancesSection)
    expect((section.props('instances') as Container[]).map((c) => c.containerId))
      .toEqual(['ctr-1', 'ctr-2'])
  })

  // The instances view is the way into Container Detail; without this the operator has no path
  // from the workload to the thing actually running.
  it('opens Container Detail for the instance the section names', async () => {
    const wrapper = mountDetail()
    await flushPromises()

    wrapper.findComponent(InstancesSection).vm.$emit('open-instance', 'ctr-1')
    await flushPromises()

    expect(routerMocks.push).toHaveBeenCalledWith({
      name: 'container-detail',
      params: { containerId: 'ctr-1' },
    })
  })

  // Inspecting every instance would fan a request per container out on each page load, so one
  // stands in — and the section says whose facts these are rather than implying they are the group's.
  it('inspects one instance and names it', async () => {
    api.listContainers.mockResolvedValue({
      items: [
        container({ containerId: 'ctr-stopped', name: '/media-web-0', status: 'exited' }),
        container({ containerId: 'ctr-running', name: '/media-web-1' }),
      ],
      total: 2,
    })

    const wrapper = mountDetail()
    await flushPromises()

    // The running one: a stopped container's ports and mounts describe what is not serving.
    expect(api.inspectContainer).toHaveBeenCalledTimes(1)
    expect(api.inspectContainer).toHaveBeenCalledWith('ctr-running', expect.anything())
    expect(wrapper.text()).toContain('media-web-1')
  })
})

// The runtime drawer these logs would open is service-scoped, and a container-backed workload has
// no service. An enabled button that opens nothing is worse than one that says why it cannot.
// A Compose service and a standalone container carry runhold.group exactly as a Swarm service does:
// the grouping is part of the declaration, and it is surfaced read-only wherever a workload is
// inspected.
describe('ContainerWorkloadDetail group label', () => {
  it('adds the declared group to the identity rows', async () => {
    const wrapper = mountDetail(composeIdentity, workload({ group: 'edge' }))
    await flushPromises()

    const row = wrapper.findAll('.kv .k').find((key) => key.text() === 'Group')

    expect(row, 'a workload with a group must show it').toBeDefined()
    expect(row!.element.nextElementSibling?.textContent).toBe('edge')
  })

  it('adds no group row when the workload declares none', async () => {
    const wrapper = mountDetail()
    await flushPromises()

    expect(wrapper.findAll('.kv .k').some((key) => key.text() === 'Group')).toBe(false)
  })
})

describe('ContainerWorkloadDetail logs support', () => {
  it('offers no working logs button and says why', async () => {
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const wrapper = mount(ContainerWorkloadDetail, {
      props: { workload: workload(), identity: composeIdentity, blocked: false },
      global: {
        stubs: {
          ChipList: true, PortsTable: true, NetworksTable: true, MountsTable: true,
          InstancesSection: true,
        },
        plugins: [makeTestI18n(), [VueQueryPlugin, { queryClient }]],
      },
    })
    await flushPromises()

    // .link-btn is LogsSupport's own "open logs" control, asserted by class so the check does not
    // depend on the label's wording.
    expect(wrapper.find('.logsupport .link-btn').exists()).toBe(false)
    expect(wrapper.text()).toContain('Instances section')
  })
})

describe('ContainerWorkloadDetail image reporting', () => {
  it('lists every image in play when the instances disagree', async () => {
    const wrapper = mountDetail(
      composeIdentity,
      workload({ imageRef: '', imageState: 'mixed', imageRefs: ['nginx:1.27', 'nginx:1.28'] }),
    )
    await flushPromises()

    expect(wrapper.text()).toContain('nginx:1.27')
    expect(wrapper.text()).toContain('nginx:1.28')
  })

  // KV keys its rows on the label, so repeating one label per image renders duplicate Vue keys and
  // patches unreliably when the set changes.
  it('labels each image row distinctly', async () => {
    const wrapper = mountDetail(
      composeIdentity,
      workload({ imageRef: '', imageState: 'mixed', imageRefs: ['nginx:1.27', 'nginx:1.28'] }),
    )
    await flushPromises()

    const labels = wrapper.findAll('.kv .k').map((k) => k.text())
    expect(new Set(labels).size).toBe(labels.length)
  })

  it('shows the server refusal reason when a refresh is unavailable', async () => {
    const wrapper = mountDetail(
      composeIdentity,
      workload({ refreshBlockedReason: 'digest refresh is not available for this workload type' }),
    )
    await flushPromises()

    expect(wrapper.text()).toContain('digest refresh is not available for this workload type')
  })
})
