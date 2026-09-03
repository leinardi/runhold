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
import { defineComponent, ref } from 'vue'
import { mount } from '@vue/test-utils'
import { useProblems } from '@/composables/useProblems'
import { listAgentsData, listImagesData, listJobsData, listServicesData } from '@/demo/adapter'

const { mockPush, mockUseQuery } = vi.hoisted(() => ({
  mockPush: vi.fn(),
  mockUseQuery: vi.fn(),
}))

vi.mock('vue-router', () => ({
  useRouter: () => ({ push: mockPush }),
}))
vi.mock('@tanstack/vue-query', () => ({
  useQuery: mockUseQuery,
}))
vi.mock('@/api/services', () => ({
  listServices: vi.fn(),
  serviceKeys: { list: (p?: unknown) => ['services', 'list', p ?? {}] },
}))
vi.mock('@/api/agents', () => ({
  listAgents: vi.fn(),
  agentKeys: { list: () => ['agents', 'list'] },
}))
vi.mock('@/api/images', () => ({
  listImages: vi.fn(),
  listFailedImageRefreshHistory: vi.fn(),
  imageKeys: {
    list: () => ['images', 'list'],
    failedRefreshHistory: () => ['images', 'refresh-history', 'failed'],
  },
}))
vi.mock('@/api/maintenance', () => ({
  listJobs: vi.fn(),
  maintenanceKeys: { jobs: () => ['maintenance', 'jobs'] },
}))
vi.mock('@lucide/vue', () => ({ CircleX: {}, ImageOff: {}, Trash2: {}, Undo2: {}, WifiOff: {} }))
vi.mock('@/composables/useTimeFormat', () => ({
  formatRelative: (ts: string) => `${ts}-relative`,
}))

function mountProblems(
  services: unknown[],
  agents: unknown[],
  images: unknown[] = [],
  failedHistory: unknown[] = [],
  jobs: unknown[] = [],
) {
  mockUseQuery
    .mockReturnValueOnce({ data: ref({ items: services }) })
    .mockReturnValueOnce({ data: ref(agents) })
    .mockReturnValueOnce({ data: ref({ items: images }) })
    .mockReturnValueOnce({ data: ref({ items: failedHistory }) })
    .mockReturnValueOnce({ data: ref({ items: jobs }) })

  let result: ReturnType<typeof useProblems>
  mount(defineComponent({
    setup() {
      result = useProblems()
    },
    template: '<div/>',
  }))
  return result!
}

describe('useProblems / problems computed', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('returns empty when no services or agents', () => {
    const { problems, count } = mountProblems([], [])
    expect(problems.value).toHaveLength(0)
    expect(count.value).toBe(0)
  })

  it('adds replica deficit problem when running < desired', () => {
    const { problems } = mountProblems(
      [{ serviceId: 'svc-1', name: 'web', replicasDesired: 3, replicasRunning: 1 }],
      [],
    )
    expect(problems.value).toHaveLength(1)
    expect(problems.value[0].kind).toBe('replica deficit')
    expect(problems.value[0].severity).toBe('danger')
    expect(problems.value[0].detail).toBe('1/3 replicas running')
    expect(problems.value[0].title).toBe('web')
  })

  it('combines active rollback and replica deficit', () => {
    const { problems } = mountProblems(
      [{
        serviceId: 'svc-1',
        name: 'web',
        mode: 'replicated',
        replicasDesired: 3,
        replicasRunning: 1,
        flags: ['rollback-detected'],
        forensics: { rollbackPhase: 'paused' },
      }],
      [],
    )
    expect(problems.value).toHaveLength(1)
    expect(problems.value[0].kind).toBe('rollback paused')
    expect(problems.value[0].detail).toBe('rollback paused · 1/3 replicas running')
  })

  it('does not treat a completed rollback as an active problem', () => {
    const { problems } = mountProblems(
      [{
        serviceId: 'svc-1',
        name: 'web',
        mode: 'replicated',
        replicasDesired: 2,
        replicasRunning: 2,
        flags: ['rollback-detected'],
        forensics: { rollbackPhase: 'completed' },
      }],
      [],
    )
    expect(problems.value).toHaveLength(0)
  })

  it('uses current failure reason for a replica deficit', () => {
    const { problems } = mountProblems(
      [{ serviceId: 'svc-1', name: 'web', mode: 'replicated', replicasDesired: 1, replicasRunning: 0, forensics: { failures: [{ reason: 'task exited · OOMKilled' }] } }],
      [],
    )
    expect(problems.value[0].detail).toBe('0/1 replicas running · task exited · OOMKilled')
  })

  it('does not treat completed job modes as replica deficits', () => {
    const { problems } = mountProblems(
      [{ serviceId: 'svc-1', name: 'backup', mode: 'replicated-job', replicasDesired: 1, replicasRunning: 0 }],
      [],
    )
    expect(problems.value).toHaveLength(0)
  })

  it('skips service when desired is 0', () => {
    const { problems } = mountProblems(
      [{ serviceId: 'svc-1', name: 'web', replicasDesired: 0, replicasRunning: 0 }],
      [],
    )
    expect(problems.value).toHaveLength(0)
  })

  it('skips service when all replicas running', () => {
    const { problems } = mountProblems(
      [{ serviceId: 'svc-1', name: 'web', replicasDesired: 2, replicasRunning: 2 }],
      [],
    )
    expect(problems.value).toHaveLength(0)
  })

  it('handles undefined replicasDesired/replicasRunning as 0', () => {
    const { problems } = mountProblems(
      [{ serviceId: 'svc-1', name: 'web' }],
      [],
    )
    expect(problems.value).toHaveLength(0)
  })

  it('adds agent offline problem', () => {
    const { problems } = mountProblems(
      [],
      [{ agentId: 'a1', displayName: 'node-1', hostname: 'host-1', status: 'offline' }],
    )
    expect(problems.value).toHaveLength(1)
    expect(problems.value[0].kind).toBe('agent offline')
    expect(problems.value[0].severity).toBe('warn')
    expect(problems.value[0].detail).toBe('agent offline')
    expect(problems.value[0].title).toBe('node-1')
  })

  it('uses hostname when displayName is falsy', () => {
    const { problems } = mountProblems(
      [],
      [{ agentId: 'a1', displayName: '', hostname: 'host-1', status: 'offline' }],
    )
    expect(problems.value[0].title).toBe('host-1')
  })

  it('skips online agent', () => {
    const { problems } = mountProblems(
      [],
      [{ agentId: 'a1', displayName: 'node-1', hostname: 'host-1', status: 'online' }],
    )
    expect(problems.value).toHaveLength(0)
  })

  it('skips degraded agent', () => {
    const { problems } = mountProblems(
      [],
      [{ agentId: 'a1', displayName: 'rhea', hostname: 'rhea', status: 'degraded' }],
    )
    expect(problems.value).toHaveLength(0)
  })

  it('navigate() for replica deficit pushes to workload route', () => {
    const { problems } = mountProblems(
      [{ serviceId: 'svc-42', name: 'web', replicasDesired: 2, replicasRunning: 0 }],
      [],
    )
    problems.value[0].navigate()
    expect(mockPush).toHaveBeenCalledWith('/workloads/svc-42')
  })

  it('navigate() for agent offline pushes to node detail', () => {
    const { problems } = mountProblems(
      [],
      [{ agentId: 'a1', displayName: 'n1', hostname: 'h1', nodeId: 'node-1', status: 'offline' }],
    )
    problems.value[0].navigate()
    expect(mockPush).toHaveBeenCalledWith('/nodes/node-1')
  })

  it('includes last contact for an offline agent', () => {
    const { problems } = mountProblems(
      [],
      [{ agentId: 'a1', displayName: 'n1', hostname: 'h1', status: 'offline', lastSeenAt: '2026-01-01T00:00:00Z' }],
    )
    expect(problems.value[0].detail).toBe('agent offline · last contact 2026-01-01T00:00:00Z-relative')
  })

  it('adds latest failed prune run as a problem', () => {
    const { problems } = mountProblems([], [], [], [], [{
      name: 'weekly-prune',
      type: 'prune',
      enabled: true,
      lastRun: {
        status: 'partial',
        startedAt: '2026-01-01T00:00:00Z',
        summary: { scanned: 3, updated: 2, skipped: 0, failed: 1 },
      },
    }])
    expect(problems.value).toHaveLength(1)
    expect(problems.value[0].kind).toBe('prune failure')
    expect(problems.value[0].detail).toBe('prune partial · 1 target failed · 2026-01-01T00:00:00Z-relative')
    problems.value[0].navigate()
    expect(mockPush).toHaveBeenCalledWith('/maintenance/weekly-prune')
  })

  it('ignores successful and non-prune maintenance runs', () => {
    const { problems } = mountProblems([], [], [], [], [
      { name: 'weekly-prune', type: 'prune', lastRun: { status: 'completed' } },
      { name: 'image-scan', type: 'scan', lastRun: { status: 'failed' } },
    ])
    expect(problems.value).toHaveLength(0)
  })

  it('includes a failed manual run from a disabled prune job', () => {
    const { problems } = mountProblems([], [], [], [], [{
      name: 'disabled-prune',
      type: 'prune',
      enabled: false,
      lastRun: { status: 'failed', trigger: 'manual', startedAt: '2026-01-01T00:00:00Z' },
    }])
    expect(problems.value).toHaveLength(1)
    expect(problems.value[0].title).toBe('disabled-prune')
  })

  it('accumulates problems from both services and agents', () => {
    const { problems, count } = mountProblems(
      [
        { serviceId: 's1', name: 'a', replicasDesired: 3, replicasRunning: 1 },
        { serviceId: 's2', name: 'b', replicasDesired: 2, replicasRunning: 2 },
      ],
      [{ agentId: 'a1', displayName: 'n1', hostname: 'h1', status: 'offline' }],
    )
    expect(count.value).toBe(2)
    expect(problems.value.map((p) => p.kind)).toEqual(['replica deficit', 'agent offline'])
  })

  it('adds auth-failed image as problem', () => {
    const { problems } = mountProblems([], [], [
      { imageRef: 'ghcr.io/org/app:latest', updateState: 'auth-failed', failureDetail: '401 Unauthorized' },
    ])
    expect(problems.value).toHaveLength(1)
    expect(problems.value[0].kind).toBe('registry auth failed')
    expect(problems.value[0].severity).toBe('warn')
    expect(problems.value[0].title).toBe('ghcr.io/org/app:latest')
    expect(problems.value[0].detail).toBe('401 Unauthorized')
  })

  it('skips image with non-auth-failed state', () => {
    const { problems } = mountProblems([], [], [
      { imageRef: 'nginx:latest', updateState: 'update-available' },
    ])
    expect(problems.value).toHaveLength(0)
  })

  it('adds no-credential image as problem', () => {
    const { problems } = mountProblems([], [], [
      { imageRef: 'ghcr.io/org/app:latest', updateState: 'no-credential', failureDetail: 'no credential configured for "ghcr.io"' },
    ])
    expect(problems.value).toHaveLength(1)
    expect(problems.value[0].kind).toBe('registry check failed (no-credential)')
    expect(problems.value[0].detail).toBe('no credential configured for "ghcr.io"')
  })

  it('navigate() for auth-failed image pushes to /resources/images', () => {
    const { problems } = mountProblems([], [], [
      { imageRef: 'ghcr.io/org/app:latest', updateState: 'auth-failed', failureDetail: null },
    ])
    problems.value[0].navigate()
    expect(mockPush).toHaveBeenCalledWith('/resources/images')
  })

  it('handles null servicesData gracefully', () => {
    mockUseQuery
      .mockReturnValueOnce({ data: ref(null) })
      .mockReturnValueOnce({ data: ref([]) })
      .mockReturnValueOnce({ data: ref({ items: [] }) })
      .mockReturnValueOnce({ data: ref({ items: [] }) })
      .mockReturnValueOnce({ data: ref({ items: [] }) })

    let result: ReturnType<typeof useProblems>
    mount(defineComponent({
      setup() { result = useProblems() },
      template: '<div/>',
    }))
    expect(result!.problems.value).toHaveLength(0)
  })

  it('aggregates refresh-history failures, one problem per service (latest only)', () => {
    const { problems } = mountProblems([], [], [], [
      { targetType: 'service', targetId: 'svc-1', serviceId: 'svc-1', imageRef: 'ghcr.io/org/app:latest', outcome: 'failed', failureDetail: 'timeout', failureClass: 'transport', startedAt: '2026-01-01T00:00:00Z', actor: 'scheduler', decision: 'unknown' },
      { targetType: 'service', targetId: 'svc-1', serviceId: 'svc-1', imageRef: 'ghcr.io/org/app:latest', outcome: 'failed', failureDetail: 'older failure', failureClass: 'transport', startedAt: '2025-12-01T00:00:00Z', actor: 'scheduler', decision: 'unknown' },
      { targetType: 'service', targetId: 'svc-2', serviceId: 'svc-2', imageRef: 'nginx:latest', outcome: 'failed', failureDetail: '401 Unauthorized', failureClass: 'auth', startedAt: '2026-01-02T00:00:00Z', actor: 'scheduler', decision: 'unknown' },
    ])
    expect(problems.value).toHaveLength(2)
    expect(problems.value.map((p) => p.kind)).toEqual(['refresh failed', 'refresh failed'])
  })

  // A Compose workload has no service ID, so the feed has to be deduplicated by target. Keying off
  // serviceId would collapse every Compose run into one undefined entry and hide all but the first.
  it('keeps one problem per Compose target, which carries no service ID', () => {
    const { problems } = mountProblems([], [], [], [
      { targetType: 'compose_service', targetId: 'cmp_media_web', targetName: 'media/web', imageRef: 'ghcr.io/org/app:1', outcome: 'timeout', failureDetail: null, failureClass: null, startedAt: '2026-01-01T00:00:00Z', actor: 'scheduler', decision: 'unknown' },
      { targetType: 'compose_service', targetId: 'cmp_media_api', targetName: 'media/api', imageRef: 'ghcr.io/org/api:1', outcome: 'partial', failureDetail: null, failureClass: null, startedAt: '2026-01-01T00:00:00Z', actor: 'scheduler', decision: 'unknown' },
    ])
    expect(problems.value).toHaveLength(2)
    expect(problems.value.map((p) => p.kind))
      .toEqual(['refresh outcome unknown', 'refresh partially applied'])
    expect(problems.value[0].detail)
      .toBe('the refresh may or may not have taken effect · 2026-01-01T00:00:00Z-relative')
  })

  it('refresh-history failure detail includes startedAt timestamp', () => {
    const { problems } = mountProblems([], [], [], [
      { targetType: 'service', targetId: 'svc-1', serviceId: 'svc-1', imageRef: 'ghcr.io/org/app:latest', outcome: 'failed', failureDetail: 'timeout', failureClass: null, startedAt: '2026-01-01T00:00:00Z', actor: 'scheduler', decision: 'unknown' },
    ])
    expect(problems.value[0].detail).toBe('timeout · 2026-01-01T00:00:00Z-relative')
  })

  it('history failure takes precedence over current-state failure for same imageRef', () => {
    const { problems } = mountProblems([], [], [
      { imageRef: 'ghcr.io/org/app:latest', updateState: 'auth-failed', failureDetail: 'current-state failure' },
    ], [
      { targetType: 'service', targetId: 'svc-1', serviceId: 'svc-1', imageRef: 'ghcr.io/org/app:latest', outcome: 'failed', failureDetail: 'history failure', failureClass: 'auth', startedAt: '2026-01-01T00:00:00Z', actor: 'scheduler', decision: 'unknown' },
    ])
    expect(problems.value).toHaveLength(1)
    expect(problems.value[0].kind).toBe('refresh failed')
    expect(problems.value[0].detail).toContain('history failure')
  })

  it('current-state failures still appear when no history entry for that ref', () => {
    const { problems } = mountProblems([], [], [
      { imageRef: 'ghcr.io/org/app:latest', updateState: 'auth-failed', failureDetail: '401 Unauthorized' },
    ], [
      { targetType: 'service', targetId: 'svc-99', serviceId: 'svc-99', imageRef: 'nginx:latest', outcome: 'failed', failureDetail: 'unrelated', failureClass: null, startedAt: '2026-01-01T00:00:00Z', actor: 'scheduler', decision: 'unknown' },
    ])
    const kinds = problems.value.map((p) => p.kind)
    expect(kinds).toContain('registry auth failed')
    expect(kinds).toContain('refresh failed')
    expect(problems.value).toHaveLength(2)
  })

  it('a stale history failure of a different class does not hide a current, different problem', () => {
    const { problems } = mountProblems([], [], [
      { imageRef: 'ghcr.io/org/app:latest', updateState: 'no-credential', failureClass: 'no_credential', failureDetail: 'no credential configured for "ghcr.io"' },
    ], [
      { targetType: 'service', targetId: 'svc-1', serviceId: 'svc-1', imageRef: 'ghcr.io/org/app:latest', outcome: 'failed', failureDetail: 'old auth failure', failureClass: 'auth', startedAt: '2026-01-01T00:00:00Z', actor: 'scheduler', decision: 'unknown' },
    ])
    const kinds = problems.value.map((p) => p.kind)
    expect(kinds).toContain('registry check failed (no-credential)')
    expect(kinds).toContain('refresh failed')
    expect(problems.value).toHaveLength(2)
  })

  it('a history failure of the same class still dedups against the current problem', () => {
    const { problems } = mountProblems([], [], [
      { imageRef: 'ghcr.io/org/app:latest', updateState: 'no-credential', failureClass: 'no_credential', failureDetail: 'no credential configured for "ghcr.io"' },
    ], [
      { targetType: 'service', targetId: 'svc-1', serviceId: 'svc-1', imageRef: 'ghcr.io/org/app:latest', outcome: 'failed', failureDetail: 'no credential configured for "ghcr.io"', failureClass: 'no_credential', startedAt: '2026-01-01T00:00:00Z', actor: 'scheduler', decision: 'unknown' },
    ])
    expect(problems.value).toHaveLength(1)
    expect(problems.value[0].kind).toBe('refresh failed')
  })

  it('dedup is order-independent: no_credential history entry first, auth entry second', () => {
    const { problems } = mountProblems([], [], [
      { imageRef: 'ghcr.io/org/app:latest', updateState: 'no-credential', failureClass: 'no_credential', failureDetail: 'no credential configured for "ghcr.io"' },
    ], [
      { targetType: 'service', targetId: 'svc-1', serviceId: 'svc-1', imageRef: 'ghcr.io/org/app:latest', outcome: 'failed', failureDetail: 'no credential configured for "ghcr.io"', failureClass: 'no_credential', startedAt: '2026-01-01T00:00:00Z', actor: 'scheduler', decision: 'unknown' },
      { targetType: 'service', targetId: 'svc-2', serviceId: 'svc-2', imageRef: 'ghcr.io/org/app:latest', outcome: 'failed', failureDetail: 'old auth failure', failureClass: 'auth', startedAt: '2026-01-01T00:00:00Z', actor: 'scheduler', decision: 'unknown' },
    ])
    const kinds = problems.value.map((p) => p.kind)
    expect(kinds).not.toContain('registry check failed (no-credential)')
  })

  it('dedup is order-independent: auth history entry first, no_credential entry second', () => {
    const { problems } = mountProblems([], [], [
      { imageRef: 'ghcr.io/org/app:latest', updateState: 'no-credential', failureClass: 'no_credential', failureDetail: 'no credential configured for "ghcr.io"' },
    ], [
      { targetType: 'service', targetId: 'svc-2', serviceId: 'svc-2', imageRef: 'ghcr.io/org/app:latest', outcome: 'failed', failureDetail: 'old auth failure', failureClass: 'auth', startedAt: '2026-01-01T00:00:00Z', actor: 'scheduler', decision: 'unknown' },
      { targetType: 'service', targetId: 'svc-1', serviceId: 'svc-1', imageRef: 'ghcr.io/org/app:latest', outcome: 'failed', failureDetail: 'no credential configured for "ghcr.io"', failureClass: 'no_credential', startedAt: '2026-01-01T00:00:00Z', actor: 'scheduler', decision: 'unknown' },
    ])
    const kinds = problems.value.map((p) => p.kind)
    expect(kinds).not.toContain('registry check failed (no-credential)')
  })

  it('navigate() for refresh-history failure pushes to /resources/images', () => {
    const { problems } = mountProblems([], [], [], [
      { targetType: 'service', targetId: 'svc-1', serviceId: 'svc-1', imageRef: 'ghcr.io/org/app:latest', outcome: 'failed', failureDetail: null, failureClass: null, startedAt: '2026-01-01T00:00:00Z', actor: 'scheduler', decision: 'unknown' },
    ])
    problems.value[0].navigate()
    expect(mockPush).toHaveBeenCalledWith('/resources/images')
  })

  it('matches canonical v0.5 demo problem fixtures', () => {
    const services = listServicesData(new URLSearchParams()).items
    const agents = listAgentsData()
    const images = listImagesData().items
    const jobs = listJobsData().items
    const { problems } = mountProblems(services, agents, images, [], jobs)

    expect(services.find((service) => service.name === 'internal-api')?.updateState).toBe('auth-failed')
    expect(services.find((service) => service.name === 'traefik')?.updateState).toBe('update-available')
    expect(services.find((service) => service.name === 'payments')?.updateState).toBe('update-available')
    // v0.7: the fixture's newer major is a real state now, and it is deliberately not a problem —
    // the list below is unchanged, because a version that exists elsewhere is not an incident.
    expect(services.find((service) => service.name === 'redis-cache')?.updateState)
      .toBe('major-available')

    expect(problems.value.map((problem) => problem.title)).toEqual([
      'redis-cache',
      'api-gateway',
      'payments',
      'helios',
      'ghcr.io/acme/internal-api:2.4',
      'prune',
    ])
  })
})
