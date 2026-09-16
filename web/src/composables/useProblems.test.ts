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
import { useProblems, useNodeDiskPressure } from '@/composables/useProblems'
import { makeTestI18n } from '@/test/i18n'
import type { Problem } from '@/api/problems'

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
vi.mock('@/api/problems', () => ({
  listProblems: vi.fn(),
  problemKeys: { all: ['problems'], list: () => ['problems', 'list'] },
}))

function problem(overrides: Partial<Problem>): Problem {
  return {
    id: 'replica_deficit:service:svc-1',
    kind: 'replica_deficit',
    severity: 'danger',
    title: 'web',
    detail: '1/3 replicas running',
    targetType: 'service',
    targetId: 'svc-1',
    ...overrides,
  }
}

function mountProblems(items: Problem[], total = items.length) {
  mockUseQuery.mockReturnValue({
    data: ref({ items, total }),
    isPending: ref(false),
    isError: ref(false),
  })

  let result: ReturnType<typeof useProblems>
  mount(defineComponent({
    setup() {
      result = useProblems()

      return () => null
    },
  }), { global: { plugins: [makeTestI18n()] } })

  return result!
}

describe('useProblems', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('renders what the projection reported, untouched', () => {
    const { problems } = mountProblems([problem({})])

    expect(problems.value).toHaveLength(1)
    expect(problems.value[0].title).toBe('web')
    expect(problems.value[0].detail).toBe('1/3 replicas running')
    expect(problems.value[0].severity).toBe('danger')
  })

  // A kind is an API enum, and an operator reading a raw `container_unhealthy` on a dashboard row
  // is the console failing to translate its own vocabulary.
  it('gives every kind a readable tag', () => {
    const kinds: Problem['kind'][] = [
      'replica_deficit', 'task_failed', 'rollback_active',
      'container_unhealthy', 'container_restarting', 'agent_offline',
      'image_refresh_failed', 'registry_auth_failed', 'registry_check_failed',
      'prune_failed', 'node_disk_pressure',
    ]

    const { problems } = mountProblems(kinds.map((kind, idx) => problem({ id: `p-${idx}`, kind })))

    for (const row of problems.value) {
      expect(row.kind).not.toContain('_')
      expect(row.kind).not.toContain('dashboard.page')
      expect(row.icon).toBeTruthy()
    }
  })

  // The count is the projection's own total, not the length of what happened to render.
  it('reports the total the server sent', () => {
    const { count } = mountProblems([problem({})], 7)

    expect(count.value).toBe(7)
  })

  it.each<[Problem['targetType'], Partial<Problem>, string]>([
    ['service', { targetId: 'svc-1' }, '/workloads/svc-1'],
    ['container', { targetId: 'ctr-1' }, '/containers/ctr-1'],
    ['node', { targetId: 'node-1' }, '/nodes/node-1'],
    ['job', { targetId: 'nightly prune' }, '/maintenance/nightly%20prune'],
    ['image', { targetId: 'nginx:1.27' }, '/resources/images'],
  ])('navigates a %s problem to the surface that shows it', (targetType, overrides, route) => {
    const { problems } = mountProblems([problem({ targetType, ...overrides })])

    problems.value[0].navigate()
    expect(mockPush).toHaveBeenCalledWith(route)
  })

  // An agent has no page of its own, and the node is where its disabled actions live. An agent bound
  // to no node has no node page either, and Settings > Agents is the only surface listing it.
  it('navigates an offline agent to its node, and to Settings > Agents when it has none', () => {
    const { problems } = mountProblems([
      problem({ id: 'a1', kind: 'agent_offline', targetType: 'agent', targetId: 'agent-1', nodeId: 'node-9' }),
      problem({ id: 'a2', kind: 'agent_offline', targetType: 'agent', targetId: 'agent-2' }),
    ])

    problems.value[0].navigate()
    expect(mockPush).toHaveBeenCalledWith('/nodes/node-9')

    problems.value[1].navigate()
    expect(mockPush).toHaveBeenCalledWith('/settings?section=agents')
  })

  // The cold start from the bug report: Docker never came up, so the agent has no node.
  it('navigates a nodeless degraded agent to Settings > Agents', () => {
    const { problems } = mountProblems([
      problem({ id: 'd1', kind: 'agent_degraded', targetType: 'agent', targetId: 'agent-3' }),
    ])

    problems.value[0].navigate()
    expect(mockPush).toHaveBeenCalledWith('/settings?section=agents')
  })
})

describe('useNodeDiskPressure', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  function mountPressure(items: Problem[]) {
    mockUseQuery.mockReturnValue({
      data: ref({ items, total: items.length }),
      isPending: ref(false),
      isError: ref(false),
    })

    let result: ReturnType<typeof useNodeDiskPressure>
    mount(defineComponent({
      setup() {
        result = useNodeDiskPressure()

        return () => null
      },
    }), { global: { plugins: [makeTestI18n()] } })

    return result!
  }

  // The node surfaces read the projection's verdict rather than comparing a percentage themselves,
  // so a retuned threshold cannot leave the node badge and the dashboard row disagreeing.
  it('answers with the severity the projection gave that node, and nothing for the rest', () => {
    const { severityFor } = mountPressure([
      problem({
        id: 'd1',
        kind: 'node_disk_pressure',
        severity: 'danger',
        targetType: 'node',
        targetId: 'node-1',
        nodeId: 'node-1',
      }),
      problem({ id: 'r1', kind: 'replica_deficit' }),
    ])

    expect(severityFor('node-1')).toBe('danger')
    expect(severityFor('node-2')).toBeUndefined()
  })
})
