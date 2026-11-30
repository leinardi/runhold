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
import { mount } from '@vue/test-utils'
import { matchCommands } from '@/lib/commandMatch'
import { useCommandRegistry, type CommandCandidate } from '@/composables/useCommandRegistry'
import { makeContainer, makeJob, makeNode, makeService, makeWorkload } from '@/test/fixtures'
import { makeTestI18n } from '@/test/i18n'
import type { Image } from '@/api/images'

const sessionMocks = vi.hoisted(() => ({ isAdmin: { value: false } }))
const dataByKey = vi.hoisted(() => ({} as Record<string, unknown>))
const enabledByKey = vi.hoisted(() => ({} as Record<string, unknown>))

vi.mock('@/composables/useSession', () => ({
  useSession: () => ({ isAdmin: sessionMocks.isAdmin }),
}))

// Buckets are the real key factories' root segment -- 'services', 'nodes', 'maintenance' and so
// on -- because the registry's queries are one per resource and no two share a root.
const queryFnByKey = vi.hoisted(() => ({} as Record<string, (ctx: { signal: AbortSignal }) => Promise<unknown>>))

vi.mock('@tanstack/vue-query', () => ({
  useQuery: (opts: {
    queryKey: readonly unknown[]
    queryFn: (ctx: { signal: AbortSignal }) => Promise<unknown>
    enabled: unknown
  }) => {
    const key = opts.queryKey[0] as string
    enabledByKey[key] = opts.enabled
    queryFnByKey[key] = opts.queryFn
    return { data: ref(dataByKey[key]) }
  },
}))

const apiFetch = vi.hoisted(() => vi.fn())

vi.mock('@/api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/client')>()),
  apiFetch,
}))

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

const serviceFixture = makeService({ serviceId: 'svc-1', name: 'api', imageRef: 'registry/api:latest', imageDigest: 'sha256:abc', stackName: 'core' })

const nodeFixture = makeNode({
  nodeId: 'node-1', hostname: 'node-1.local', addr: '10.0.0.1', role: 'worker', availability: 'active', status: 'ready', agentStatus: 'online',
})

const jobFixture = makeJob({ name: 'digest-refresh', type: 'digest_refresh', enabled: true, schedule: '0 4 * * *' })
const scanJobFixture = makeJob({ name: 'image-scan', type: 'scan', enabled: true, schedule: '30 8 * * *' })

const containerFixture = makeContainer({
  containerId: 'c-1', name: 'api.1.xyz', nodeId: 'node-1', status: 'running',
})

const imageFixture = {
  imageRef: 'registry/api:latest', updateState: 'update-available', runningDigest: 'sha256:old', remoteDigest: 'sha256:new',
  registry: 'registry', repository: 'api', usedByServices: ['svc-1'],
} as unknown as Image

describe('useCommandRegistry resource lists', () => {
  // The palette finds a resource by name only if it has the resource: a list that stopped at the
  // API's default page of 100 would leave the rest unfindable.
  it.each(['networks', 'volumes', 'configs', 'secrets'])('fetches every %s, page by page', async (kind) => {
    apiFetch.mockReset()
    apiFetch.mockImplementation((url: string) => {
      const q = new URL(url, 'http://x').searchParams
      const offset = Number(q.get('offset') ?? 0)
      const window = Math.max(0, Math.min(Number(q.get('limit') ?? 100), 961 - offset))

      return Promise.resolve({ items: Array.from({ length: window }, (_, i) => ({ id: offset + i })), total: 961 })
    })
    mountRegistry(ref(true))

    const result = await queryFnByKey[kind]!({ signal: new AbortController().signal }) as { items: unknown[] }

    expect(result.items).toHaveLength(961)
    expect(apiFetch).toHaveBeenCalledTimes(2)
  })
})

describe('useCommandRegistry', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    sessionMocks.isAdmin.value = false
    for (const key of Object.keys(dataByKey)) delete dataByKey[key]
    for (const key of Object.keys(enabledByKey)) delete enabledByKey[key]
  })

  it('always includes the fixed goto entries with their routes', () => {
    const { candidates } = mountRegistry(ref(true))
    const goto = candidates.filter((c) => c.group === 'goto' && c.id.startsWith('goto-'))
    expect(goto).toHaveLength(8)
    expect(goto.find((c) => c.id === 'goto-maintenance')?.route).toBe('/maintenance')
  })

  // command-search.md: Go to is generated from the canonical navigation, so it follows the sidebar.
  it('offers Go to in the sidebar\'s order', () => {
    const { candidates } = mountRegistry(ref(true))

    expect(candidates.filter((c) => c.group === 'goto').map((c) => c.id)).toEqual([
      'goto-dashboard', 'goto-workloads', 'goto-containers', 'goto-resources',
      'goto-nodes', 'goto-maintenance', 'goto-activity', 'goto-settings',
      'view-workloads-attention', 'view-workloads-updates', 'view-problems',
    ])
  })

  // An operator asks for a view by what is wrong ("show failed services"), and lands on the list
  // already narrowed to it (QA-17).
  it.each([
    ['show failed services', 'view-workloads-attention', '/workloads?filter=needsAttention'],
    ['show updates', 'view-workloads-updates', '/workloads?filter=updatesAvailable'],
    ['degraded', 'view-problems', '/'],
  ])('finds the %s view, routed to the filtered list', (query, id, route) => {
    const { candidates } = mountRegistry(ref(true))

    const [first] = matchCommands(candidates, query, 9)

    expect(first).toMatchObject({ id, route })
  })

  // The action labels read "Logs — name", and an operator types the verb and the name either way
  // round; the keywords carry both so the order does not matter.
  it.each(['logs api', 'api logs'])('finds the logs action for %s', (query) => {
    dataByKey.services = { items: [serviceFixture] }
    const { candidates } = mountRegistry(ref(true))

    expect(matchCommands(candidates, query, 9).map((c) => c.id)).toContain('action-workload-logs-svc-1')
    expect(candidates.find((c) => c.id === 'action-workload-logs-svc-1')!.keywords).toEqual(['logs', 'api'])
  })

  // QA-106: Compose workloads join the Workloads group, and their refresh opportunities sit with the
  // Swarm ones in Maintenance, for an admin only. (The mock answers both workload lists alike.)
  it('lists a Compose workload and, for an admin, its refresh opportunity', () => {
    dataByKey.services = { items: [serviceFixture] }
    dataByKey.workloads = { items: [makeWorkload({ id: 'cmp_x', type: 'compose', name: 'web', project: 'media', updateState: 'update-available', refreshBlockedReason: null })] }
    sessionMocks.isAdmin.value = true
    const { candidates } = mountRegistry(ref(true))

    const workloads = candidates.filter((c) => c.group === 'workloads').map((c) => c.route)
    expect(workloads).toContain('/workloads/svc-1')
    expect(workloads).toContain('/workloads/cmp_x')
    expect(candidates.find((c) => c.id === 'refresh-opportunity-cmp_x')).toMatchObject({ group: 'maintenance', route: '/workloads/cmp_x?confirm=refresh-digest' })

    sessionMocks.isAdmin.value = false
    expect(mountRegistry(ref(true)).candidates.some((c) => c.id === 'refresh-opportunity-cmp_x')).toBe(false)
  })

  // Q-3: the full image re-check opens the Images tab's confirmation, for an admin only.
  it('offers an admin the re-check of every image, and a viewer nothing', () => {
    sessionMocks.isAdmin.value = true
    expect(mountRegistry(ref(true)).candidates.find((c) => c.id === 'images-check-all')).toMatchObject({
      group: 'actions',
      label: 'Refresh images (re-check all)',
      route: '/resources/images?confirm=check-all',
    })

    sessionMocks.isAdmin.value = false
    expect(mountRegistry(ref(true)).candidates.some((c) => c.id === 'images-check-all')).toBe(false)
  })

  it('gates every list query on the active ref so idle pages pay no fetches', () => {
    const active = ref(false)
    mountRegistry(active)
    for (const key of ['services', 'containers', 'nodes', 'networks', 'volumes', 'configs', 'secrets', 'images', 'audit', 'maintenance', 'workloads']) {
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
    dataByKey.maintenance = { items: [jobFixture] }
    const { candidates } = mountRegistry(ref(true))
    const maint = candidates.filter((c) => c.group === 'maintenance')
    expect(maint).toHaveLength(1)
    expect(maint[0]).toMatchObject({ id: 'job-digest-refresh', route: '/maintenance/digest-refresh' })
  })

  it('adds admin-only run/dry-run candidates that navigate to the same confirmation as the page', () => {
    sessionMocks.isAdmin.value = true
    dataByKey.maintenance = { items: [jobFixture] }
    const { candidates } = mountRegistry(ref(true))
    const run = candidates.find((c) => c.id === 'job-run-digest-refresh')
    const dryRun = candidates.find((c) => c.id === 'job-dryrun-digest-refresh')

    expect(run).toMatchObject({ danger: true, route: '/maintenance/digest-refresh?confirm=run' })
    expect(run!.blockedReason).toBeUndefined()
    expect(dryRun).toMatchObject({ danger: true, route: '/maintenance/digest-refresh?confirm=dryrun' })
  })

  it('blocks run/dry-run candidates with a reason when every one of the job\'s own targets is unreachable', () => {
    sessionMocks.isAdmin.value = true
    dataByKey.maintenance = {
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
    dataByKey.maintenance = {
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

  // QA-95: a scan runs on its click, so the palette never starts one; it opens the job with Run now focused.
  it("routes a scan's Run now to its job with Run now focused, not danger and never a confirm", () => {
    sessionMocks.isAdmin.value = true
    dataByKey.maintenance = { items: [scanJobFixture] }
    const { candidates } = mountRegistry(ref(true))
    const run = candidates.find((c) => c.id === 'job-run-image-scan')

    expect(run!.danger).toBeUndefined()
    expect(run!.route).toBe('/maintenance/image-scan?focus=run')
  })

  it('blocks the scan job dry-run candidate as monitor-only regardless of agent health', () => {
    sessionMocks.isAdmin.value = true
    dataByKey.maintenance = { items: [scanJobFixture] }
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

  describe('actions group', () => {
    it('emits a workload restart candidate routed through the same confirmation as the card, for an admin', () => {
      sessionMocks.isAdmin.value = true
      dataByKey.services = { items: [serviceFixture] }
      const { candidates } = mountRegistry(ref(true))
      const restart = candidates.find((c) => c.id === 'action-workload-restart-svc-1')

      expect(restart).toMatchObject({ group: 'actions', danger: true, route: '/workloads/svc-1?confirm=restart' })
      expect(restart!.label).toContain('api')
      expect(restart!.blockedReason).toBeUndefined()
    })

    // Restart/remove/refresh-digest all dispatch to admin-only endpoints (server.go's
    // adminRouter group) — a viewer must get the same blocked-reason treatment as terminal,
    // never an enabled route whose Confirm click would just 403.
    it('blocks workload restart/remove for a viewer with the admin-only reason and no route', () => {
      sessionMocks.isAdmin.value = false
      dataByKey.services = { items: [serviceFixture] }
      const { candidates } = mountRegistry(ref(true))
      const restart = candidates.find((c) => c.id === 'action-workload-restart-svc-1')
      const remove = candidates.find((c) => c.id === 'action-workload-remove-svc-1')

      expect(restart!.blockedReason).toBe('Admin role required')
      expect(restart!.route).toBeUndefined()
      expect(remove!.blockedReason).toBe('Admin role required')
      expect(remove!.route).toBeUndefined()
    })

    // The card and the detail page block Restart while the service's rollout is in flight; the
    // palette reads the same gate, so it never offers what they refuse (command-search.md).
    it.each([
      ['updating', 'Update in progress — wait for completion'],
      ['paused', 'Update paused — resume or roll back the service before restarting'],
      ['rollback_paused', 'Rollback paused — resolve it before restarting'],
    ])('blocks workload restart while the rollout is %s, with the action bar\'s reason', (updateState, reason) => {
      sessionMocks.isAdmin.value = true
      dataByKey.services = { items: [{ ...serviceFixture, forensics: { updateState } }] }
      const { candidates } = mountRegistry(ref(true))
      const restart = candidates.find((c) => c.id === 'action-workload-restart-svc-1')
      const logs = candidates.find((c) => c.id === 'action-workload-logs-svc-1')

      expect(restart!.blockedReason).toBe(reason)
      expect(restart!.route).toBeUndefined()
      expect(logs!.route).toBe('/workloads/svc-1?runtime=logs')
    })

    it('blocks workload mutating actions with the agent-offline reason when every node is offline, regardless of role', () => {
      sessionMocks.isAdmin.value = true
      dataByKey.services = { items: [serviceFixture] }
      dataByKey.nodes = [{ ...nodeFixture, agentStatus: 'offline' }]
      const { candidates } = mountRegistry(ref(true))
      const restart = candidates.find((c) => c.id === 'action-workload-restart-svc-1')
      const inspect = candidates.find((c) => c.id === 'action-workload-inspect-svc-1')

      expect(restart!.blockedReason).toBe('Agent offline — action unavailable')
      expect(restart!.route).toBeUndefined()
      // Inspect is read-only and is never blocked by agent reachability or role.
      expect(inspect!.blockedReason).toBeUndefined()
      expect(inspect!.route).toBe('/workloads/svc-1?runtime=inspect')
    })

    it('never executes a mutating workload candidate directly — it only carries a route', () => {
      sessionMocks.isAdmin.value = true
      dataByKey.services = { items: [serviceFixture] }
      const { candidates } = mountRegistry(ref(true))
      const remove = candidates.find((c) => c.id === 'action-workload-remove-svc-1')

      expect(remove!.run).toBeUndefined()
      expect(remove!.route).toBe('/workloads/svc-1?confirm=remove')
    })

    it('blocks the workload terminal candidate when the service runs no task', () => {
      sessionMocks.isAdmin.value = true
      dataByKey.services = { items: [{ ...serviceFixture, replicasRunning: 0 }] }
      const { candidates } = mountRegistry(ref(true))
      const terminal = candidates.find((c) => c.id === 'action-workload-terminal-svc-1')

      expect(terminal!.blockedReason).toBe('No running task to attach to')
      expect(terminal!.route).toBeUndefined()
    })

    it('gates the workload terminal candidate on admin, independent of agent health', () => {
      sessionMocks.isAdmin.value = false
      dataByKey.services = { items: [serviceFixture] }
      const { candidates } = mountRegistry(ref(true))
      const terminal = candidates.find((c) => c.id === 'action-workload-terminal-svc-1')

      expect(terminal!.blockedReason).toBe('Admin role required')
      expect(terminal!.route).toBeUndefined()
    })

    it('blocks container restart/stop/remove for a viewer — all three dispatch to admin-only endpoints', () => {
      sessionMocks.isAdmin.value = false
      dataByKey.containers = { items: [containerFixture] }
      dataByKey.nodes = [nodeFixture]
      const { candidates } = mountRegistry(ref(true))
      const restart = candidates.find((c) => c.id === 'action-container-restart-c-1')
      const stop = candidates.find((c) => c.id === 'action-container-stop-c-1')
      const remove = candidates.find((c) => c.id === 'action-container-remove-c-1')

      for (const candidate of [restart, stop, remove]) {
        expect(candidate!.blockedReason).toBe('Admin role required')
        expect(candidate!.route).toBeUndefined()
      }
    })

    it('gates a container action on that container\'s own node reachability, not the fleet-wide signal', () => {
      sessionMocks.isAdmin.value = true
      dataByKey.containers = { items: [containerFixture] }
      dataByKey.nodes = [{ ...nodeFixture, nodeId: 'node-1', agentStatus: 'offline' }, { ...nodeFixture, nodeId: 'node-2', agentStatus: 'online' }]
      const { candidates } = mountRegistry(ref(true))
      const restart = candidates.find((c) => c.id === 'action-container-restart-c-1')

      expect(restart!.blockedReason).toBe('Agent offline — action unavailable')
    })

    it('emits an enabled container restart candidate for an admin when its node agent is online', () => {
      sessionMocks.isAdmin.value = true
      dataByKey.containers = { items: [containerFixture] }
      dataByKey.nodes = [nodeFixture]
      const { candidates } = mountRegistry(ref(true))
      const restart = candidates.find((c) => c.id === 'action-container-restart-c-1')

      expect(restart).toMatchObject({ danger: true, route: '/containers/c-1?confirm=restart' })
    })

    it('blocks the container stop candidate for an admin when the container is already stopped', () => {
      sessionMocks.isAdmin.value = true
      dataByKey.containers = { items: [{ ...containerFixture, status: 'exited' }] }
      dataByKey.nodes = [nodeFixture]
      const { candidates } = mountRegistry(ref(true))
      const stop = candidates.find((c) => c.id === 'action-container-stop-c-1')

      expect(stop!.blockedReason).toBe('Already stopped')
    })

    // QA-197: docker stop stops a paused container.
    it('offers the container stop candidate for a paused container', () => {
      sessionMocks.isAdmin.value = true
      dataByKey.containers = { items: [{ ...containerFixture, status: 'paused' }] }
      dataByKey.nodes = [nodeFixture]
      const { candidates } = mountRegistry(ref(true))
      const stop = candidates.find((c) => c.id === 'action-container-stop-c-1')

      expect(stop!.blockedReason).toBeUndefined()
    })

    it('emits a node prune-preview candidate for an admin that deep-links to the node detail page', () => {
      sessionMocks.isAdmin.value = true
      dataByKey.nodes = [nodeFixture]
      const { candidates } = mountRegistry(ref(true))
      const preview = candidates.find((c) => c.id === 'action-node-prune-preview-node-1')

      expect(preview).toMatchObject({ group: 'actions', route: '/nodes/node-1?preview=prune' })
    })

    // Node-scoped prune preview dispatches to POST /nodes/{id}/prune/plan — admin-only.
    it('blocks the node prune-preview candidate for a viewer with the admin-only reason and no route', () => {
      sessionMocks.isAdmin.value = false
      dataByKey.nodes = [nodeFixture]
      const { candidates } = mountRegistry(ref(true))
      const preview = candidates.find((c) => c.id === 'action-node-prune-preview-node-1')

      expect(preview!.blockedReason).toBe('Admin role required')
      expect(preview!.route).toBeUndefined()
    })

    it('blocks the node prune-preview candidate when the node agent is unreachable, regardless of role', () => {
      sessionMocks.isAdmin.value = true
      dataByKey.nodes = [{ ...nodeFixture, agentStatus: 'offline' }]
      const { candidates } = mountRegistry(ref(true))
      const preview = candidates.find((c) => c.id === 'action-node-prune-preview-node-1')

      expect(preview!.blockedReason).toBe('Agent offline — action unavailable')
      expect(preview!.route).toBeUndefined()
    })
  })
})
