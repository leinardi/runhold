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

import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import DashboardPage from './DashboardPage.vue'
import { mountWithQuery } from '@/test/mountQuery'
import { routerLinkStub } from '@/test/stubs'
import { makeAgent, makeJob, makeNode, makeService, makeWorkload } from '@/test/fixtures'
import type { Service } from '@/api/services'
import type { Job } from '@/api/maintenance'
import { listTasks } from '@/api/tasks'
import { listWorkloads } from '@/api/workloads'
import { listJobsData, listServicesData, listWorkloadsData } from '@/demo/adapter'
import ComposeRefreshDialog from '@/components/ComposeRefreshDialog.vue'
import DigestRefreshDialog from '@/components/DigestRefreshDialog.vue'
import InventoryStrip from '@/components/InventoryStrip.vue'

const mutationMocks = vi.hoisted(() => ({
  refreshDigest: vi.fn().mockResolvedValue({}),
  refreshWorkloadDigest: vi.fn().mockResolvedValue({}),
}))
const toastMocks = await vi.hoisted(async () => {
  const { toastSpies } = await import('@/test/mocks')
  return toastSpies()
})
const releaseToastMocks = vi.hoisted(() => ({ showReleaseToast: vi.fn() }))

const fixtures = vi.hoisted(() => ({
  services: [] as Service[],
  jobs: [] as Job[],
  nodes: [] as unknown[],
  agents: [] as unknown[],
  problemsError: false,
  jobsError: false,
  admin: true,
  sessionPending: false,
}))

vi.mock('vue-router', () => ({
  useRouter: () => ({ push: vi.fn() }),
}))

vi.mock('@/composables/useSession', async () => {
  const { computed } = await import('vue')
  return {
    useSession: () => ({
      isAdmin: computed(() => fixtures.admin),
      isSessionPending: computed(() => fixtures.sessionPending),
    }),
  }
})

vi.mock('@/composables/useToast', () => ({ useToast: () => toastMocks }))
vi.mock('@/lib/releaseToast', () => ({ showReleaseToast: releaseToastMocks.showReleaseToast }))
vi.mock('@/api/mutations', () => ({
  refreshDigest: mutationMocks.refreshDigest,
  refreshWorkloadDigest: mutationMocks.refreshWorkloadDigest,
}))

vi.mock('@/api/services', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/services')>()),
  listServices: vi.fn().mockImplementation(() => Promise.resolve({ items: fixtures.services, total: fixtures.services.length })),
}))

vi.mock('@/api/nodes', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/nodes')>()),
  listNodes: vi.fn().mockImplementation(() => Promise.resolve(fixtures.nodes)),
}))

vi.mock('@/api/problems', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/problems')>()),
  listProblems: vi.fn().mockImplementation(() => fixtures.problemsError
    ? Promise.reject(new Error('problems unavailable'))
    : Promise.resolve({ items: [], total: 0 })),
}))

vi.mock('@/api/containers', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/containers')>()),
  listContainers: vi.fn().mockResolvedValue({ items: [], total: 0 }),
}))

vi.mock('@/api/tasks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/tasks')>()),
  listTasks: vi.fn().mockResolvedValue({
    items: [{ taskId: 'task-1', serviceId: 'svc-traefik', nodeId: 'node-1', desiredState: 'running' }],
    total: 1,
  }),
}))

vi.mock('@/api/agents', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/agents')>()),
  listAgents: vi.fn().mockImplementation(() => Promise.resolve(fixtures.agents)),
}))

vi.mock('@/api/workloads', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/workloads')>()),
  listWorkloads: vi.fn().mockResolvedValue({ items: [], total: 14 }),
}))

vi.mock('@/api/audit', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/audit')>()),
  listAuditEvents: vi.fn().mockResolvedValue({ events: [], total: 0 }),
}))

vi.mock('@/api/images', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/images')>()),
  listImages: vi.fn().mockResolvedValue({ items: [], total: 0 }),
  listFailedImageRefreshHistory: vi.fn().mockResolvedValue({ items: [], total: 0 }),
}))

vi.mock('@/api/maintenance', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/maintenance')>()),
  listJobs: vi.fn().mockImplementation(() => fixtures.jobsError
    ? Promise.reject(new Error('jobs unavailable'))
    : Promise.resolve({ items: fixtures.jobs, total: fixtures.jobs.length })),
}))

function service(serviceId: string, name: string, updateState: Service['updateState']): Service {
  return makeService({
    serviceId,
    name,
    imageRef: `${name}:latest`,
    replicasDesired: 1,
    replicasRunning: 1,
    imageDigest: 'sha256:running',
    remoteDigest: 'sha256:remote',
    updateState,
    collectedAt: '2026-06-03T14:30:00Z',
  })
}

function mountPage() {
  return mountWithQuery(DashboardPage, {
    stubs: {
      RouterLink: routerLinkStub,
      InventoryStrip: true,
      ProblemRow: true,
      ActivityListHeader: true,
      ActivityRow: true,
      DigestRefreshDialog: true,
      ComposeRefreshDialog: true,
    },
  })
}

// Every test starts from no Compose workloads; one that needs them sets its own.
beforeEach(() => {
  vi.mocked(listWorkloads).mockResolvedValue({ items: [], total: 14 } as never)
})

describe('DashboardPage maintenance opportunities', () => {
  beforeEach(() => {
    fixtures.services = []
    fixtures.jobs = []
    fixtures.nodes = [makeNode({ hostname: 'pollux' })]
    fixtures.problemsError = false
    fixtures.jobsError = false
    fixtures.admin = true
    fixtures.sessionPending = false
    mutationMocks.refreshDigest.mockReset().mockResolvedValue({})
    vi.mocked(listTasks).mockClear()
    toastMocks.success.mockClear()
    toastMocks.error.mockClear()
  })

  it('renders individual digest updates followed by configured prune jobs', async () => {
    fixtures.services = [
      service('svc-traefik', 'traefik', 'update-available'),
      service('svc-payments', 'payments', 'update-available'),
      service('svc-current', 'postgres', 'current'),
    ]
    fixtures.jobs = [
      makeJob({ name: 'prune', type: 'prune', schedule: '30 4 * * 0' }),
      makeJob({ name: 'image-scan', type: 'scan', schedule: '30 8 * * *' }),
    ]

    const wrapper = mountPage()
    expect(wrapper.find('[aria-label="Available maintenance"] .skel-block').exists()).toBe(true)
    await flushPromises()

    const section = wrapper.find('[aria-label="Available maintenance"]')
    expect(section.findAll('.maint-opp')).toHaveLength(3)
    expect(section.text()).toContain('traefik · Digest refresh available')
    expect(section.text()).toContain('payments · Digest refresh available')
    expect(section.text()).toContain('prune · Prune preview available')
    expect(section.text()).not.toContain('same-reference digest updates')

    const routes = section.findAll('[href]').map((link) => link.attributes('href'))
    expect(routes).toEqual(['/maintenance/prune?confirm=dryrun'])
    expect(section.findAll('button.mo-btn--primary')).toHaveLength(2)
  })

  // Two projects' "web" are two workloads, so a row names its project (QA-49). A stack deploy
  // already prefixes the service with its stack, which is not repeated; a workload with no project
  // reads as its name alone. The rows are ordered as they read, not by the raw name: zoo's "api"
  // comes last although "api" sorts first.
  it('names each digest refresh with its project', async () => {
    fixtures.services = [
      { ...service('svc-edge', 'edge_traefik', 'update-available'), stackName: 'edge' },
      { ...service('svc-loose', 'loose', 'update-available'), stackName: null },
    ]
    vi.mocked(listWorkloads).mockResolvedValue({
      items: [
        makeWorkload({
          id: 'cmp_web', name: 'web', type: 'compose', project: 'media', updateState: 'update-available',
          refreshCommand: ['docker', 'compose', 'up', '-d'],
        }),
        makeWorkload({
          id: 'cmp_api', name: 'api', type: 'compose', project: 'zoo', updateState: 'update-available',
          refreshCommand: ['docker', 'compose', 'up', '-d'],
        }),
      ],
      total: 2,
    } as never)

    const wrapper = mountPage()
    await flushPromises()

    const rows = wrapper.findAll('[aria-label="Available maintenance"] .maint-opp .mo-main__nm').map((row) => row.text())
    expect(rows).toEqual([
      'edge / traefik · Digest refresh available',
      'loose · Digest refresh available',
      'media / web · Digest refresh available',
      'zoo / api · Digest refresh available',
    ])
  })

  it('renders maintenance empty state without digest updates or prune jobs', async () => {
    fixtures.services = [service('svc-current', 'postgres', 'current')]
    fixtures.jobs = [
      makeJob({ name: 'image-scan', type: 'scan', schedule: '30 8 * * *' }),
    ]

    const wrapper = mountPage()
    await flushPromises()

    const section = wrapper.find('[aria-label="Available maintenance"]')
    expect(section.findAll('.maint-opp')).toHaveLength(0)
    expect(section.text()).toContain('No maintenance opportunities right now.')
  })

  it('excludes updates owned by an offline agent', async () => {
    fixtures.services = [{
      ...service('svc-offline', 'redis-cache', 'update-available'),
      flags: ['agent-offline'],
    }]

    const wrapper = mountPage()
    await flushPromises()

    const section = wrapper.find('[aria-label="Available maintenance"]')
    expect(section.findAll('.maint-opp')).toHaveLength(0)
    expect(section.text()).toContain('No maintenance opportunities right now.')
  })

  it('gives viewers a workload link instead of a refresh action', async () => {
    fixtures.admin = false
    fixtures.services = [service('svc-traefik', 'traefik', 'update-available')]

    const wrapper = mountPage()
    await flushPromises()

    const section = wrapper.find('[aria-label="Available maintenance"]')
    expect(section.text()).toContain('View workload')
    expect(section.find('[href]').attributes('href')).toBe('/workloads/svc-traefik')
    expect(section.find('.mo-btn--primary').exists()).toBe(false)
  })

  it('opens and confirms digest refresh directly on Dashboard for admins', async () => {
    fixtures.services = [service('svc-traefik', 'traefik', 'update-available')]

    const wrapper = mountPage()
    await flushPromises()
    expect(listTasks).not.toHaveBeenCalled()
    await wrapper.find('button.mo-btn--primary').trigger('click')
    await flushPromises()

    const dialog = wrapper.findComponent(DigestRefreshDialog)
    expect(dialog.props('open')).toBe(true)
    expect(dialog.props('service')).toMatchObject({
      imageDigest: 'sha256:running',
      remoteDigest: 'sha256:remote',
    })
    expect(dialog.props('nodeNames')).toEqual(['pollux'])
    expect(listTasks).toHaveBeenCalledWith({ serviceId: 'svc-traefik', limit: 500 }, expect.any(AbortSignal))
    dialog.vm.$emit('confirm')
    await flushPromises()

    expect(mutationMocks.refreshDigest).toHaveBeenCalledWith('svc-traefik')
    expect(toastMocks.success).toHaveBeenCalled()
  })

  it('disables only the service whose digest refresh is running', async () => {
    fixtures.services = [
      service('svc-traefik', 'traefik', 'update-available'),
      service('svc-payments', 'payments', 'update-available'),
    ]
    let finishRefresh: (() => void) | undefined
    mutationMocks.refreshDigest.mockImplementationOnce(() => new Promise((resolve) => {
      finishRefresh = () => resolve({})
    }))

    const wrapper = mountPage()
    await flushPromises()
    const buttons = wrapper.findAll('button.mo-btn--primary')
    await buttons[0]!.trigger('click')
    wrapper.findComponent(DigestRefreshDialog).vm.$emit('confirm')
    await flushPromises()

    expect(buttons[0]!.attributes('disabled')).toBeDefined()
    expect(buttons[1]!.attributes('disabled')).toBeUndefined()

    finishRefresh?.()
    await flushPromises()
  })

  it('reports a digest refresh failure', async () => {
    fixtures.services = [service('svc-traefik', 'traefik', 'update-available')]
    mutationMocks.refreshDigest.mockRejectedValueOnce(new Error('registry unavailable'))

    const wrapper = mountPage()
    await flushPromises()
    await wrapper.find('button.mo-btn--primary').trigger('click')
    wrapper.findComponent(DigestRefreshDialog).vm.$emit('confirm')
    await flushPromises()

    expect(toastMocks.error).toHaveBeenCalledWith('registry unavailable')
    expect(toastMocks.success).not.toHaveBeenCalled()
  })

  it('keeps maintenance skeleton visible until session role resolves', async () => {
    fixtures.sessionPending = true
    fixtures.services = [service('svc-traefik', 'traefik', 'update-available')]

    const wrapper = mountPage()
    await flushPromises()

    const section = wrapper.find('[aria-label="Available maintenance"]')
    expect(section.find('.skel-block').exists()).toBe(true)
    expect(section.findAll('.maint-opp')).toHaveLength(0)
  })

  it('does not advertise disabled prune jobs', async () => {
    fixtures.jobs = [
      makeJob({ name: 'prune', type: 'prune', enabled: false, schedule: '30 4 * * 0' }),
    ]

    const wrapper = mountPage()
    await flushPromises()

    const section = wrapper.find('[aria-label="Available maintenance"]')
    expect(section.findAll('.maint-opp')).toHaveLength(0)
    expect(section.text()).toContain('No maintenance opportunities right now.')
  })

  // What a prune would free is now a measurement each agent reports, so the row says the number
  // instead of describing the job. The node count is part of the claim: a total that spanned only
  // the nodes that happened to answer, without saying so, would read as a cluster-wide figure.
  it('states reclaimable space across the nodes that reported a reading', async () => {
    fixtures.jobs = [
      makeJob({ name: 'prune', type: 'prune', schedule: '30 4 * * 0' }),
    ]
    fixtures.nodes = [
      makeNode({ hostname: 'pollux', telemetry: { reclaimableBytes: 8_200_000_000, collectedAt: '2026-06-03T14:30:00Z' } }),
      makeNode({ nodeId: 'node-2', hostname: 'castor', telemetry: { reclaimableBytes: 2_100_000_000, collectedAt: '2026-06-03T14:30:00Z' } }),
      makeNode({ nodeId: 'node-3', hostname: 'vega' }),
    ]

    const wrapper = mountPage()
    await flushPromises()

    const section = wrapper.find('[aria-label="Available maintenance"]')
    expect(section.text()).toContain('≈ 10.3 GB reclaimable across 2 nodes')
  })

  // No agent has reported a reading, so the row describes the job rather than inventing a total.
  it('falls back to describing the prune job when no node reported a reading', async () => {
    fixtures.jobs = [
      makeJob({ name: 'prune', type: 'prune', schedule: '30 4 * * 0' }),
    ]
    fixtures.nodes = [makeNode({ hostname: 'pollux' })]

    const wrapper = mountPage()
    await flushPromises()

    const section = wrapper.find('[aria-label="Available maintenance"]')
    expect(section.text()).toContain('Review configured targets and protected resources')
    expect(section.text()).not.toContain('reclaimable across')
  })

  it('shows an error instead of an empty state when jobs fail to load', async () => {
    fixtures.jobsError = true

    const wrapper = mountPage()
    await flushPromises()

    const section = wrapper.find('[aria-label="Available maintenance"]')
    expect(section.text()).toContain('Maintenance opportunities unavailable.')
    expect(section.text()).not.toContain('No maintenance opportunities right now.')
    expect(section.find('.error-banner').element.parentElement).toBe(section.element)
  })

  // ui/dashboard.md: a same-reference digest refresh is offered for a Compose service as for a Swarm
  // one, through the workload-scoped endpoint the card uses, and only when the server would take it.
  it('offers a refreshable Compose workload and refreshes it through its own endpoint', async () => {
    const jellyfin = makeWorkload({
      id: 'wl-jellyfin', name: 'jellyfin', type: 'compose', updateState: 'update-available',
      refreshCommand: ['docker', 'compose', 'up', '-d'],
    })
    const blocked = makeWorkload({
      id: 'wl-blocked', name: 'blocked', type: 'compose', updateState: 'update-available',
      refreshCommand: ['docker', 'compose', 'up', '-d'], refreshBlockedReason: 'Agent offline',
    })
    vi.mocked(listWorkloads).mockImplementation((params) => Promise.resolve(params?.type === 'compose'
      ? { items: [jellyfin, blocked], total: 2 }
      : { items: [], total: 14 }) as never)
    mutationMocks.refreshWorkloadDigest.mockClear()

    const wrapper = mountPage()
    await flushPromises()

    const section = wrapper.find('[aria-label="Available maintenance"]')
    expect(section.findAll('.maint-opp').map((row) => row.find('.mo-main__nm').text()))
      .toEqual(['jellyfin · Digest refresh available'])

    await section.get('.mo-btn--primary').trigger('click')
    const dialog = wrapper.findComponent(ComposeRefreshDialog)
    expect(dialog.props('workload')).toMatchObject({ id: 'wl-jellyfin' })

    dialog.vm.$emit('confirm')
    await flushPromises()

    expect(mutationMocks.refreshWorkloadDigest).toHaveBeenCalledWith('wl-jellyfin')
    expect(mutationMocks.refreshDigest).not.toHaveBeenCalled()
    expect(toastMocks.success).toHaveBeenCalled()
  })

  it('matches canonical v0.5 demo maintenance fixtures', async () => {
    fixtures.services = listServicesData(new URLSearchParams()).items
    fixtures.jobs = listJobsData().items
    // The Compose rows come from the compose workloads list; the tile's own read asks for no type.
    vi.mocked(listWorkloads).mockImplementation((params) => Promise.resolve((params?.type === 'compose'
      ? listWorkloadsData(new URLSearchParams({ type: 'compose' }))
      : { items: [], total: 14 }) as never))

    const wrapper = mountPage()
    await flushPromises()

    const section = wrapper.find('[aria-label="Available maintenance"]')
    // The demo fixtures carry two workloads on a newer major as of v0.7 — a healthy one and one
    // whose agent is offline — so the section shows the informational rows beside the actionable
    // ones.
    expect(section.findAll('.maint-opp').map((row) => row.find('.mo-main__nm').text())).toEqual([
      'core / payments · Digest refresh available',
      'edge / traefik · Digest refresh available',
      'media / jellyfin · Digest refresh available',
      'postgres · New major available — 16.2 → 17.0',
      'redis-cache · New major available — 7.2 → 7.4',
      'prune · Prune preview available',
    ])
    expect(section.text()).toContain('Runhold will not upgrade')
  })
})

// The row is an opportunity like a digest refresh, and unlike one it is not an action Runhold can
// take: adopting a major means changing a declared reference.
describe('DashboardPage new-major rows', () => {
  function majorService(): Service {
    return makeService({
      ...service('svc-api', 'api', 'major-available'),
      release: {
        status: 'major-available',
        runningTag: '5.1.4',
        latestMajor: '6.0.0',
        candidates: [{ tag: '6.0.0', kind: 'major' }],
        policySource: 'default',
      },
    })
  }

  beforeEach(() => {
    fixtures.services = []
    fixtures.jobs = []
    fixtures.nodes = [makeNode({ hostname: 'pollux' })]
    fixtures.problemsError = false
    fixtures.jobsError = false
    fixtures.admin = true
    fixtures.sessionPending = false
    mutationMocks.refreshDigest.mockReset().mockResolvedValue({})
    releaseToastMocks.showReleaseToast.mockReset()
  })

  it('lists one row per service on a newer major, naming both versions', async () => {
    fixtures.services = [majorService()]

    const wrapper = mountPage()
    await flushPromises()

    const section = wrapper.find('[aria-label="Available maintenance"]')

    expect(section.findAll('.maint-opp').map((row) => row.find('.mo-main__nm').text())).toEqual([
      'api · New major available — 5.1.4 → 6.0.0',
    ])
    expect(section.text()).toContain('Runhold will not upgrade')
  })

  // The section renders its empty state on count alone, so a cluster whose only opportunity is a
  // newer major must not be told there is nothing to do.
  it('counts toward the section instead of leaving it empty', async () => {
    fixtures.services = [majorService()]

    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.find('[aria-label="Available maintenance"]').text())
      .not.toContain('No maintenance opportunities')
  })

  it('offers only an explanation, never a refresh', async () => {
    fixtures.services = [majorService()]

    const wrapper = mountPage()
    await flushPromises()

    const row = wrapper.find('[aria-label="Available maintenance"] .maint-opp')

    expect(row.find('.mo-btn--primary').exists()).toBe(false)

    await row.get('button.mo-btn').trigger('click')

    expect(mutationMocks.refreshDigest).not.toHaveBeenCalled()
    expect(releaseToastMocks.showReleaseToast).toHaveBeenCalledWith({
      imageRef: 'api:latest',
      tag: '6.0.0',
    })
  })

  // A minor or patch release is real but not this row: the dashboard section is for the states an
  // operator is expected to act on, and D1 raises only a major to the workload's own state.
  it('leaves lesser releases out of the section', async () => {
    fixtures.services = [makeService({
      ...service('svc-api', 'api', 'current'),
      release: {
        status: 'minor-available',
        runningTag: '5.1.4',
        latestMinor: '5.2.0',
        candidates: [{ tag: '5.2.0', kind: 'minor' }],
        policySource: 'default',
      },
    })]

    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.find('[aria-label="Available maintenance"]').text())
      .toContain('No maintenance opportunities')
  })
})

// One query now stands behind the whole Problems feed. An empty list and an unanswered question
// look identical on screen, and only one of them means nothing is wrong.
describe('DashboardPage problems feed', () => {
  beforeEach(() => {
    fixtures.services = []
    fixtures.jobs = []
    fixtures.nodes = [makeNode({ hostname: 'pollux' })]
    fixtures.problemsError = false
    fixtures.jobsError = false
    fixtures.admin = true
    fixtures.sessionPending = false
  })

  it('says the feed could not be read instead of giving an all-clear', async () => {
    fixtures.problemsError = true

    const wrapper = mountPage()
    await flushPromises()

    const section = wrapper.find('[aria-label="Problems"]')
    expect(section.text()).toContain('Problems unavailable.')
    expect(section.text()).not.toContain('Nothing needs your attention.')
  })

  it('gives the all-clear only when the feed answered and was empty', async () => {
    const wrapper = mountPage()
    await flushPromises()

    const section = wrapper.find('[aria-label="Problems"]')
    expect(section.text()).toContain('Nothing needs your attention.')
  })
})

describe('DashboardPage inventory strip', () => {
  beforeEach(() => {
    fixtures.services = []
    fixtures.jobs = []
    fixtures.nodes = [makeNode({ hostname: 'pollux' })]
    fixtures.agents = []
    fixtures.problemsError = false
    fixtures.jobsError = false
    fixtures.admin = true
    fixtures.sessionPending = false
  })

  // A degraded agent is connected but cannot reach Docker, so it is not online: with one degraded
  // agent the strip must read 0/1, not the all-clear 1/1 the bug report showed.
  it('counts only online agents as online', async () => {
    fixtures.agents = [
      makeAgent({ agentId: 'a1', status: 'online' }),
      makeAgent({ agentId: 'a2', status: 'degraded' }),
      makeAgent({ agentId: 'a3', status: 'offline' }),
    ]

    const wrapper = mountPage()
    await flushPromises()

    const strip = wrapper.findComponent(InventoryStrip)
    expect(strip.props('onlineAgents')).toBe(1)
    expect(strip.props('totalAgents')).toBe(3)
  })

  // ui/dashboard.md: the tile counts every tracked workload, Compose and standalone included — the
  // Workloads list's total — not only the Swarm services the maintenance rows read.
  it('counts every tracked workload, not the Swarm services', async () => {
    const wrapper = mountPage()
    await flushPromises()

    expect(listWorkloads).toHaveBeenCalledWith({ limit: 1 }, expect.anything())
    expect(wrapper.findComponent(InventoryStrip).props('workloadCount')).toBe(14)
  })
})

// QA-110: compact density reaches the Dashboard: its section gaps and card padding read the density
// tokens (theming-and-i18n.md), so they tighten with the rest of the console. jsdom applies no
// stylesheet, so the rules are pinned by their source.
describe('DashboardPage density', () => {
  const source = readFileSync(resolve(process.cwd(), 'src/pages/DashboardPage.vue'), 'utf8')

  it('spaces its sections by the density section gap', () => {
    expect(source).toMatch(/\.dash-section \{\s*margin-bottom: var\(--density-section-gap\);/)
  })

  it('pads its cards by the density token', () => {
    expect(source).toMatch(/\.card \{[^}]*padding: calc\(var\(--density-cell-padding-y\)/)
  })
})
