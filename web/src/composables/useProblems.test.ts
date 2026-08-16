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
vi.mock('@lucide/vue', () => ({ WifiOff: {}, ImageOff: {} }))
vi.mock('@/composables/useTimeFormat', () => ({
  formatRelative: (ts: string) => `${ts}-relative`,
}))

function mountProblems(services: unknown[], agents: unknown[], images: unknown[] = [], failedHistory: unknown[] = []) {
  mockUseQuery
    .mockReturnValueOnce({ data: ref({ items: services }) })
    .mockReturnValueOnce({ data: ref(agents) })
    .mockReturnValueOnce({ data: ref({ items: images }) })
    .mockReturnValueOnce({ data: ref({ items: failedHistory }) })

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

  it('navigate() for agent offline pushes to /nodes', () => {
    const { problems } = mountProblems(
      [],
      [{ agentId: 'a1', displayName: 'n1', hostname: 'h1', status: 'offline' }],
    )
    problems.value[0].navigate()
    expect(mockPush).toHaveBeenCalledWith('/nodes')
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

    let result: ReturnType<typeof useProblems>
    mount(defineComponent({
      setup() { result = useProblems() },
      template: '<div/>',
    }))
    expect(result!.problems.value).toHaveLength(0)
  })

  it('aggregates refresh-history failures, one problem per service (latest only)', () => {
    const { problems } = mountProblems([], [], [], [
      { serviceId: 'svc-1', imageRef: 'ghcr.io/org/app:latest', outcome: 'failed', failureDetail: 'timeout', failureClass: 'transport', startedAt: '2026-01-01T00:00:00Z', actor: 'scheduler', decision: 'unknown' },
      { serviceId: 'svc-1', imageRef: 'ghcr.io/org/app:latest', outcome: 'failed', failureDetail: 'older failure', failureClass: 'transport', startedAt: '2025-12-01T00:00:00Z', actor: 'scheduler', decision: 'unknown' },
      { serviceId: 'svc-2', imageRef: 'nginx:latest', outcome: 'failed', failureDetail: '401 Unauthorized', failureClass: 'auth', startedAt: '2026-01-02T00:00:00Z', actor: 'scheduler', decision: 'unknown' },
    ])
    expect(problems.value).toHaveLength(2)
    expect(problems.value.map((p) => p.kind)).toEqual(['refresh failed', 'refresh failed'])
  })

  it('refresh-history failure detail includes startedAt timestamp', () => {
    const { problems } = mountProblems([], [], [], [
      { serviceId: 'svc-1', imageRef: 'ghcr.io/org/app:latest', outcome: 'failed', failureDetail: 'timeout', failureClass: null, startedAt: '2026-01-01T00:00:00Z', actor: 'scheduler', decision: 'unknown' },
    ])
    expect(problems.value[0].detail).toBe('timeout · 2026-01-01T00:00:00Z-relative')
  })

  it('history failure takes precedence over current-state failure for same imageRef', () => {
    const { problems } = mountProblems([], [], [
      { imageRef: 'ghcr.io/org/app:latest', updateState: 'auth-failed', failureDetail: 'current-state failure' },
    ], [
      { serviceId: 'svc-1', imageRef: 'ghcr.io/org/app:latest', outcome: 'failed', failureDetail: 'history failure', failureClass: 'auth', startedAt: '2026-01-01T00:00:00Z', actor: 'scheduler', decision: 'unknown' },
    ])
    expect(problems.value).toHaveLength(1)
    expect(problems.value[0].kind).toBe('refresh failed')
    expect(problems.value[0].detail).toContain('history failure')
  })

  it('current-state failures still appear when no history entry for that ref', () => {
    const { problems } = mountProblems([], [], [
      { imageRef: 'ghcr.io/org/app:latest', updateState: 'auth-failed', failureDetail: '401 Unauthorized' },
    ], [
      { serviceId: 'svc-99', imageRef: 'nginx:latest', outcome: 'failed', failureDetail: 'unrelated', failureClass: null, startedAt: '2026-01-01T00:00:00Z', actor: 'scheduler', decision: 'unknown' },
    ])
    const kinds = problems.value.map((p) => p.kind)
    expect(kinds).toContain('registry auth failed')
    expect(kinds).toContain('refresh failed')
    expect(problems.value).toHaveLength(2)
  })

  it('navigate() for refresh-history failure pushes to /resources/images', () => {
    const { problems } = mountProblems([], [], [], [
      { serviceId: 'svc-1', imageRef: 'ghcr.io/org/app:latest', outcome: 'failed', failureDetail: null, failureClass: null, startedAt: '2026-01-01T00:00:00Z', actor: 'scheduler', decision: 'unknown' },
    ])
    problems.value[0].navigate()
    expect(mockPush).toHaveBeenCalledWith('/resources/images')
  })
})
