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

/* eslint-disable vue/one-component-per-file */
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { defineComponent, ref, type Ref } from 'vue'
import { mount } from '@vue/test-utils'
import { useCommandRegistry, type CommandCandidate } from '@/composables/useCommandRegistry'
import { makeTestI18n } from '@/test/i18n'
import type { Service } from '@/api/services'
import type { Node } from '@/api/nodes'
import type { Image } from '@/api/images'
import type { Job } from '@/api/maintenance'

const sessionMocks = vi.hoisted(() => ({ isAdmin: { value: false } }))
const dataByKey = vi.hoisted(() => ({} as Record<string, unknown>))
const enabledByKey = vi.hoisted(() => ({} as Record<string, unknown>))

vi.mock('@/composables/useSession', () => ({
  useSession: () => ({ isAdmin: sessionMocks.isAdmin }),
}))

vi.mock('@tanstack/vue-query', () => ({
  useQuery: (opts: { queryKey: readonly unknown[]; enabled: unknown }) => {
    const key = opts.queryKey[0] as string
    enabledByKey[key] = opts.enabled
    return { data: ref(dataByKey[key]) }
  },
}))

vi.mock('@/api/services', () => ({ serviceKeys: { list: () => ['services', 'list', {}] } }))
vi.mock('@/api/containers', () => ({ containerKeys: { list: () => ['containers', 'list', {}] } }))
vi.mock('@/api/nodes', () => ({ nodeKeys: { list: () => ['nodes', 'list', {}] } }))
vi.mock('@/api/swarmResources', () => ({
  networkKeys: { list: () => ['networks', 'list', {}] },
  listNetworks: vi.fn(),
  configKeys: { list: () => ['configs', 'list', {}] },
  listConfigs: vi.fn(),
  secretKeys: { list: () => ['secrets', 'list', {}] },
  listSecrets: vi.fn(),
}))
vi.mock('@/api/volumes', () => ({ volumeKeys: { list: () => ['volumes', 'list', {}] } }))
vi.mock('@/api/images', () => ({ imageKeys: { list: () => ['images', 'list'] } }))
vi.mock('@/api/audit', () => ({ auditKeys: { list: (p?: unknown) => ['audit', 'list', p ?? {}] } }))
vi.mock('@/api/maintenance', () => ({ maintenanceKeys: { jobs: () => ['jobs', 'jobs'] } }))

function mountRegistry(active: Ref<boolean>): { candidates: CommandCandidate[] } {
  let result: { candidates: { value: CommandCandidate[] } }
  mount(
    defineComponent({
      setup() {
        result = useCommandRegistry(active)
        return () => null
      },
    }),
    { global: { plugins: [makeTestI18n()] } },
  )
  return { candidates: result!.candidates.value }
}

const serviceFixture = { serviceId: 'svc-1', name: 'api', imageRef: 'registry/api:latest', imageDigest: 'sha256:abc', stackName: 'core' } as unknown as Service

const nodeFixture = {
  nodeId: 'node-1', hostname: 'node-1.local', addr: '10.0.0.1', role: 'worker', availability: 'active', status: 'ready', agentStatus: 'online',
} as unknown as Node

const jobFixture = { name: 'digest-refresh', type: 'digest_refresh', enabled: true, schedule: '0 4 * * *' } as unknown as Job
const scanJobFixture = { name: 'image-scan', type: 'scan', enabled: true, schedule: '30 8 * * *' } as unknown as Job

const imageFixture = {
  imageRef: 'registry/api:latest', updateState: 'update-available', runningDigest: 'sha256:old', remoteDigest: 'sha256:new',
  registry: 'registry', repository: 'api', usedByServices: ['svc-1'],
} as unknown as Image

describe('useCommandRegistry', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    sessionMocks.isAdmin.value = false
    for (const key of Object.keys(dataByKey)) delete dataByKey[key]
    for (const key of Object.keys(enabledByKey)) delete enabledByKey[key]
  })

  it('always includes the fixed goto entries with their routes', () => {
    const { candidates } = mountRegistry(ref(true))
    const goto = candidates.filter((c) => c.group === 'goto')
    expect(goto).toHaveLength(8)
    expect(goto.find((c) => c.id === 'goto-maintenance')?.route).toBe('/maintenance')
  })

  it('gates every list query on the active ref so idle pages pay no fetches', () => {
    const active = ref(false)
    mountRegistry(active)
    for (const key of ['services', 'containers', 'nodes', 'networks', 'volumes', 'configs', 'secrets', 'images', 'audit', 'jobs']) {
      expect(enabledByKey[key]).toBe(active)
    }
  })

  it('maps a workload into a candidate with route and keyword hints', () => {
    dataByKey.services = { items: [serviceFixture] }
    const { candidates } = mountRegistry(ref(true))
    const workload = candidates.find((c) => c.id === 'workload-svc-1')
    expect(workload).toMatchObject({
      group: 'workloads',
      label: 'api',
      hint: 'registry/api:latest',
      route: '/workloads/svc-1',
    })
    expect(workload!.keywords).toEqual(['sha256:abc', 'core'])
  })

  it('maps a node into a candidate with route', () => {
    dataByKey.nodes = [nodeFixture]
    const { candidates } = mountRegistry(ref(true))
    expect(candidates.find((c) => c.id === 'node-node-1')).toMatchObject({
      group: 'nodes',
      label: 'node-1.local',
      route: '/nodes/node-1',
    })
  })

  it('lists a configured job as an open candidate for a viewer, with no run/dry-run candidates', () => {
    sessionMocks.isAdmin.value = false
    dataByKey.jobs = { items: [jobFixture] }
    const { candidates } = mountRegistry(ref(true))
    const maint = candidates.filter((c) => c.group === 'maintenance')
    expect(maint).toHaveLength(1)
    expect(maint[0]).toMatchObject({ id: 'job-digest-refresh', route: '/maintenance/digest-refresh' })
  })

  it('adds admin-only run/dry-run candidates that navigate to the same confirmation as the page', () => {
    sessionMocks.isAdmin.value = true
    dataByKey.jobs = { items: [jobFixture] }
    const { candidates } = mountRegistry(ref(true))
    const run = candidates.find((c) => c.id === 'job-run-digest-refresh')
    const dryRun = candidates.find((c) => c.id === 'job-dryrun-digest-refresh')

    expect(run).toMatchObject({ danger: true, route: '/maintenance/digest-refresh?confirm=run' })
    expect(run!.blockedReason).toBeUndefined()
    expect(dryRun).toMatchObject({ danger: true, route: '/maintenance/digest-refresh?confirm=dryrun' })
  })

  it('blocks run/dry-run candidates with a reason when every one of the job\'s own targets is unreachable', () => {
    sessionMocks.isAdmin.value = true
    dataByKey.jobs = {
      items: [{ ...jobFixture, targetNodes: [{ nodeId: 'node-1', hostname: 'node-1.local', agentState: 'offline' }] }],
    }
    const { candidates } = mountRegistry(ref(true))
    const run = candidates.find((c) => c.id === 'job-run-digest-refresh')

    expect(run!.blockedReason).toBe('All agents are offline — action unavailable')
    expect(run!.route).toBeUndefined()
    expect(run!.danger).toBeUndefined()
  })

  it('does not block run/dry-run candidates when some, but not all, of the job\'s targets are unreachable', () => {
    sessionMocks.isAdmin.value = true
    dataByKey.jobs = {
      items: [{
        ...jobFixture,
        targetNodes: [
          { nodeId: 'node-1', hostname: 'node-1.local', agentState: 'online' },
          { nodeId: 'node-2', hostname: 'node-2.local', agentState: 'offline' },
        ],
      }],
    }
    const { candidates } = mountRegistry(ref(true))
    const run = candidates.find((c) => c.id === 'job-run-digest-refresh')

    expect(run!.blockedReason).toBeUndefined()
    expect(run!.route).toBe('/maintenance/digest-refresh?confirm=run')
  })

  it('blocks the scan job dry-run candidate as monitor-only regardless of agent health', () => {
    sessionMocks.isAdmin.value = true
    dataByKey.jobs = { items: [scanJobFixture] }
    const { candidates } = mountRegistry(ref(true))
    const dryRun = candidates.find((c) => c.id === 'job-dryrun-image-scan')

    expect(dryRun!.blockedReason).toBe('Monitor-only — every scan run is already non-mutating')
    expect(dryRun!.route).toBeUndefined()
  })

  it('surfaces a digest-refresh opportunity for an admin, routed through the same confirmation as the workload page', () => {
    sessionMocks.isAdmin.value = true
    dataByKey.services = { items: [serviceFixture] }
    dataByKey.images = { items: [imageFixture] }
    const { candidates } = mountRegistry(ref(true))
    const opportunity = candidates.find((c) => c.id === 'refresh-opportunity-svc-1-registry/api:latest')

    expect(opportunity).toMatchObject({
      group: 'maintenance',
      danger: true,
      route: '/workloads/svc-1?confirm=refresh-digest',
    })
  })

  it('omits refresh opportunities for a non-admin viewer', () => {
    sessionMocks.isAdmin.value = false
    dataByKey.services = { items: [serviceFixture] }
    dataByKey.images = { items: [imageFixture] }
    const { candidates } = mountRegistry(ref(true))

    expect(candidates.find((c) => c.id.startsWith('refresh-opportunity-'))).toBeUndefined()
  })

  it('does not surface a refresh opportunity for an image that is already current', () => {
    sessionMocks.isAdmin.value = true
    dataByKey.services = { items: [serviceFixture] }
    dataByKey.images = { items: [{ ...imageFixture, updateState: 'current' }] }
    const { candidates } = mountRegistry(ref(true))

    expect(candidates.find((c) => c.id.startsWith('refresh-opportunity-'))).toBeUndefined()
  })
})
