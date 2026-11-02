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
import { flushPromises } from '@vue/test-utils'
import ContainerWorkloadDetail from './ContainerWorkloadDetail.vue'
import InstancesSection from './InstancesSection.vue'
import { makeContainer, makeWorkload } from '@/test/fixtures'
import { makeQueryClient, mountWithQuery } from '@/test/mountQuery'
import type { QueryClient } from '@tanstack/vue-query'
import { containerKeys, type Container } from '@/api/containers'
import type { Workload } from '@/api/workloads'
import type { AuditEvent } from '@/api/audit'
import ActivitySection from './ActivitySection.vue'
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

vi.mock('@/api/containers', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/containers')>()),
  listContainers: api.listContainers,
  getContainer: api.getContainer,
  inspectContainer: api.inspectContainer,
}))

vi.mock('@/api/audit', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/audit')>()),
  listAuditEvents: api.listAuditEvents,
}))

// NodeChip resolves hostnames through a query of its own; nothing here provides one.
vi.mock('@/composables/useNodeHostname', () => ({
  useNodeHostname: (id: () => string | null | undefined) => ({
    hostname: { value: id() ?? null },
  }),
}))

function container(overrides: Partial<Container> = {}): Container {
  return makeContainer({ name: '/media-web-1', nodeId: 'node-1', imageRef: 'nginx:1.27', ...overrides })
}

function workload(overrides: Partial<Workload> = {}): Workload {
  return makeWorkload({
    id: 'cmp_abc',
    type: 'compose',
    name: 'web',
    project: 'media',
    imageRef: 'nginx:1.27',
    nodes: ['worker-alpha-01'],
    agentIds: ['agent-1'],
    ...overrides,
  })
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
  queryClient?: QueryClient,
) {
  return mountWithQuery(ContainerWorkloadDetail, {
    queryClient,
    props: { workload: wl, identity, blocked: false },
    stubs: {
      LogsSupport: true, ChipList: true, PortsTable: true, NetworksTable: true,
      MountsTable: true, InstancesSection: true,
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

  // The inspect is an agent round trip, keyed outside containerKeys.all. With the component
  // mounted its query has an active observer, so an invalidation that reached it would refetch —
  // which is exactly what every inventory.updated used to do to it by prefix.
  it('does not re-inspect when the container list root is invalidated', async () => {
    const queryClient = makeQueryClient()
    mountDetail(composeIdentity, workload(), queryClient)
    await flushPromises()

    expect(api.inspectContainer).toHaveBeenCalledTimes(1)

    await queryClient.invalidateQueries({ queryKey: containerKeys.all })
    await flushPromises()

    expect(api.listContainers).toHaveBeenCalledTimes(2)
    expect(api.inspectContainer).toHaveBeenCalledTimes(1)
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

describe('ContainerWorkloadDetail section labels', () => {
  // Plain labels inside a section card, as the Swarm detail writes them: the page's heading outline
  // is its section titles, not every table inside them.
  it('labels the runtime and configuration tables without adding headings', async () => {
    const wrapper = mountDetail()
    await flushPromises()

    expect(wrapper.findAll('h4')).toHaveLength(0)
    expect(wrapper.findAll('.section-label').map((l) => l.text())).toEqual([
      'Published ports',
      'Networks',
      'Mounts',
      'Labels',
      'Environment variables · values redacted',
    ])
  })
})

describe('ContainerWorkloadDetail logs support', () => {
  it('offers no working logs button and says why', async () => {
    const wrapper = mountWithQuery(ContainerWorkloadDetail, {
      props: { workload: workload(), identity: composeIdentity, blocked: false },
      stubs: {
        ChipList: true, PortsTable: true, NetworksTable: true, MountsTable: true,
        InstancesSection: true,
      },
    })
    await flushPromises()

    // .ls-open is LogsSupport's own "open logs" control, asserted by class so the check does not
    // depend on the label's wording.
    expect(wrapper.find('.logsupport .ls-open').exists()).toBe(false)
    // A sole instance's logs open from the action bar, so no hint points at instance rows (QA-100).
    expect(wrapper.text()).not.toContain('Instances section')
  })

  it('points at the instance rows only when there are several', async () => {
    api.listContainers.mockResolvedValue({
      items: [container({ containerId: 'ctr-1' }), container({ containerId: 'ctr-2', name: '/media-web-2' })], total: 2,
    })
    const wrapper = mountWithQuery(ContainerWorkloadDetail, {
      props: { workload: workload(), identity: composeIdentity, blocked: false },
      stubs: {
        ChipList: true, PortsTable: true, NetworksTable: true, MountsTable: true,
        InstancesSection: true,
      },
    })
    await flushPromises()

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
      workload({ refreshBlockedReason: 'Unavailable — nothing declares a standalone container' }),
    )
    await flushPromises()

    expect(wrapper.text()).toContain('Unavailable — nothing declares a standalone container')
  })
})

// QA-74: a digest refresh is recorded against the workload id (cmp_…), not a container, so the
// activity reads the workload's own events too, and keeps them once the refresh replaced the
// container it was recorded next to.
describe('ContainerWorkloadDetail recent activity', () => {
  const refreshEvent: AuditEvent = {
    operationId: 'op-refresh',
    trigger: 'manual',
    actor: 'admin',
    targetType: 'compose_service',
    targetId: 'cmp_abc',
    action: 'compose_service.image_digest_refresh',
    result: 'success',
    startedAt: '2026-10-17T09:00:00Z',
  }

  beforeEach(() => {
    api.listAuditEvents.mockImplementation((params: { targetId?: string }) => Promise.resolve(
      params.targetId === 'cmp_abc' ? { events: [refreshEvent], total: 1 } : { events: [], total: 0 },
    ))
  })

  it("shows the workload's own refresh in Recent activity and Last action", async () => {
    const wrapper = mountDetail()
    await flushPromises()

    expect(api.listAuditEvents).toHaveBeenCalledWith({ targetId: 'cmp_abc', limit: 5 }, expect.anything())
    const activity = wrapper.findComponent(ActivitySection)
    expect(activity.props('events')).toEqual([refreshEvent])
    expect(activity.text()).toContain('compose_service.image_digest_refresh')
  })

  it('keeps the refresh after the instance it replaced is gone', async () => {
    const queryClient = makeQueryClient()
    const wrapper = mountDetail(composeIdentity, workload(), queryClient)
    await flushPromises()

    api.listContainers.mockResolvedValue({ items: [container({ containerId: 'ctr-new', name: '/media-web-1' })], total: 1 })
    await queryClient.invalidateQueries()
    await flushPromises()

    expect(api.listAuditEvents).toHaveBeenCalledWith({ targetId: 'ctr-new', limit: 5 }, expect.anything())
    expect(wrapper.findComponent(ActivitySection).props('events')).toEqual([refreshEvent])
  })

  it('lists an event once though two reads return it', async () => {
    api.listAuditEvents.mockResolvedValue({ events: [refreshEvent], total: 1 })
    const wrapper = mountDetail()
    await flushPromises()

    expect(wrapper.findComponent(ActivitySection).props('events')).toEqual([refreshEvent])
  })
})
