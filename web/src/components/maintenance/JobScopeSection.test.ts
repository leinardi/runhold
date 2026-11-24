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

import { describe, it, expect, vi } from 'vitest'
import JobScopeSection from './JobScopeSection.vue'
import { makeJob } from '@/test/fixtures'
import { mountWithI18n } from '@/test/mount'

const { router } = await vi.hoisted(async () => {
  const { routerHandles } = await import('@/test/mocks')
  return routerHandles()
})

vi.mock('vue-router', () => ({ useRouter: () => router }))

const everything = { includeLabels: {}, excludeLabels: {} }

function kv(wrapper: ReturnType<typeof mountWithI18n>): Record<string, string> {
  const keys = wrapper.findAll('.kv .k')
  const values = wrapper.findAll('.kv .v')
  return Object.fromEntries(keys.map((k, i) => [k.text(), values[i]!.text()]))
}

describe('JobScopeSection', () => {
  // maintenance.md, Scope & targets: scope, workload and node counts, node chips, policy
  // exclusions and what a run does.
  it('states a digest refresh\'s scope, workloads, nodes and what it does', () => {
    const wrapper = mountWithI18n(JobScopeSection, {
      props: {
        job: makeJob({
          scope: { swarmServices: everything, composeContainers: everything },
          workloadCount: 13,
          targetNodes: [
            { nodeId: 'n1', hostname: 'castor', agentState: 'online' },
            { nodeId: 'n2', hostname: 'helios', agentState: 'offline' },
          ],
        }),
      },
    })

    expect(kv(wrapper)).toMatchObject({
      'Scope': 'All workloads',
      'Workloads': '13 across 2 nodes',
      'Policy exclusions': 'Pinned and monitor-only workloads are skipped',
    })
    expect(kv(wrapper)['What a refresh is']).toMatch(/^Pulls the new digest for the same declared reference/)
  })

  // The plural belongs to the nodes, so it follows their count, not the workloads' (QA-38).
  it.each([
    [18, 1, '18 across 1 node'],
    [1, 2, '1 across 2 nodes'],
  ])('counts %i workloads across %i node(s) in the right number', (workloadCount, nodeCount, want) => {
    const targetNodes = Array.from({ length: nodeCount }, (_, idx) => ({ nodeId: `n${idx}`, hostname: `host-${idx}`, agentState: 'online' as const }))
    const wrapper = mountWithI18n(JobScopeSection, { props: { job: makeJob({ workloadCount, targetNodes }) } })

    expect(kv(wrapper)['Workloads']).toBe(want)
  })

  it('names the target kinds and labels a filtered job takes', () => {
    const wrapper = mountWithI18n(JobScopeSection, {
      props: {
        job: makeJob({
          scope: { swarmServices: { includeLabels: { 'runhold.scope': 'core' }, excludeLabels: { tier: 'dev' } } },
          workloadCount: 1,
          targetNodes: [{ nodeId: 'n1', hostname: 'castor', agentState: 'online' }],
        }),
      },
    })

    expect(kv(wrapper)).toMatchObject({
      'Scope': 'Swarm services where runhold.scope=core except tier=dev',
      'Workloads': '1 across 1 node',
    })
  })

  it('opens a node from its chip and marks an unreachable one', async () => {
    const wrapper = mountWithI18n(JobScopeSection, {
      props: {
        job: makeJob({
          targetNodes: [
            { nodeId: 'n1', hostname: 'castor', agentState: 'online' },
            { nodeId: 'n2', hostname: 'helios', agentState: 'offline' },
            { nodeId: '', agentId: 'a3', hostname: 'plain-host', agentState: 'online' },
          ],
        }),
      },
    })

    const chips = wrapper.findAll('.nodechip')
    expect(chips.map((c) => c.element.tagName)).toEqual(['BUTTON', 'BUTTON', 'SPAN'])
    expect(chips.map((c) => c.find('.offline-mark').exists())).toEqual([false, true, false])

    await chips[1]!.trigger('click')
    expect(router.push).toHaveBeenCalledWith('/nodes/n2')
  })

  it('reads a scan as monitor-only, with no workload count or nodes', () => {
    const wrapper = mountWithI18n(JobScopeSection, { props: { job: makeJob({ type: 'scan', scope: {}, targetNodes: [] }) } })

    expect(Object.keys(kv(wrapper))).toEqual(['Scope', 'Policy exclusions', 'What a run does'])
    // QA-95: a scan skips what policy pins or marks monitor-only (internal/maintenance/outcome.go),
    // so "None" was wrong.
    expect(kv(wrapper)['Policy exclusions']).toBe('Pinned and monitor-only workloads are skipped')
  })

  it('states a prune job\'s nodes and policy', () => {
    const wrapper = mountWithI18n(JobScopeSection, {
      props: {
        job: makeJob({
          type: 'prune',
          scope: { nodes: { all: true, nodeIds: [], ...everything } },
          prunePolicy: { until: '168h', containers: true, networks: true, images: true, buildCache: true, allImages: false, volumes: false },
          targetNodes: [{ nodeId: 'n1', hostname: 'castor', agentState: 'online' }],
        }),
      },
    })

    expect(kv(wrapper)['Targets']).toBe('All nodes')
    expect(kv(wrapper)).toHaveProperty('Never touched')
    expect(Object.values(kv(wrapper)).some((v) => v.startsWith('until=168h'))).toBe(true)
  })

  // QA-147: on a phone every prune row was cut to one line, hiding the end of the policy.
  it('wraps every prune text row, leaving the node chips alone', () => {
    const wrapper = mountWithI18n(JobScopeSection, {
      props: {
        job: makeJob({
          type: 'prune',
          scope: { nodes: { all: true, nodeIds: [], ...everything } },
          prunePolicy: { until: '168h', containers: true, networks: true, images: true, buildCache: true, allImages: false, volumes: false },
          targetNodes: [{ nodeId: 'n1', hostname: 'castor', agentState: 'online' }],
        }),
      },
    })

    const keys = wrapper.findAll('.kv .k').map((k) => k.text())
    const wrapped = wrapper.findAll('.kv .v').map((v) => v.classes('wrap'))
    const byKey = Object.fromEntries(keys.map((k, i) => [k, wrapped[i]]))
    expect(byKey).toMatchObject({ 'Targets': true, 'Never touched': true, 'Nodes': false })
    // The until row and the six flag rows.
    expect(wrapped.filter(Boolean)).toHaveLength(9)
  })
})
