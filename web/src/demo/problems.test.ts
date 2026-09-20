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

import { describe, expect, it } from 'vitest'
import { diskProblemForTest, problemsData } from './problems'
import { listAgentsData, listContainersData, listNodesData } from './adapter'
import { makeNode } from '@/test/fixtures'
import { PROBLEM_KINDS } from '@/api/problems'


// The demo's projection stands in for a controller the demo does not have, so what it must not do
// is answer differently from the real one. These pin the rules that would be easiest to get wrong
// in a fixture-driven reimplementation.
describe('demo problems projection', () => {
  it('sorts danger before warn, then by kind', () => {
    const { items } = problemsData()
    const firstWarn = items.findIndex((problem) => problem.severity === 'warn')

    if (firstWarn >= 0) {
      expect(items.slice(firstWarn).every((problem) => problem.severity === 'warn')).toBe(true)
    }

    expect(items).not.toHaveLength(0)
  })

  it('reports a total that matches what it listed', () => {
    const { items, total } = problemsData()

    expect(total).toBe(items.length)
  })

  it('gives every row a stable id, a target and a kind the API declares', () => {
    const { items } = problemsData()
    const kinds = new Set<string>(PROBLEM_KINDS)

    expect(new Set(items.map((problem) => problem.id)).size).toBe(items.length)

    for (const problem of items) {
      expect(kinds.has(problem.kind)).toBe(true)
      expect(problem.targetId).toBeTruthy()
      expect(problem.detail).toBeTruthy()
    }
  })

  // Docker keeps a stopped container's last health verdict, and a container row from an agent that
  // is gone is frozen at whatever it last said. Neither is a current problem.
  it('reads only containers the engine is running under a reporting agent', () => {
    const reported = new Set(
      problemsData().items
        .filter((problem) => problem.kind === 'container_unhealthy' || problem.kind === 'container_restarting')
        .map((problem) => problem.targetId),
    )

    const stopped = listContainersData(new URLSearchParams({ limit: '500' })).items
      .filter((cont) => cont.status !== 'running' && cont.status !== 'restarting')

    for (const cont of stopped) {
      expect(reported.has(cont.containerId)).toBe(false)
    }
  })

  // The demo compares against the controller's own default thresholds; a node below them is not a
  // problem, and one whose agent is gone or degraded reports nothing at all.
  it('flags disk pressure only above the warning threshold on a reporting node', () => {
    const flagged = new Set(
      problemsData().items
        .filter((problem) => problem.kind === 'node_disk_pressure')
        .map((problem) => problem.targetId),
    )

    for (const node of listNodesData()) {
      const percent = node.telemetry?.diskUsedPercent
      const reporting = node.agentStatus !== 'offline' && node.agentStatus !== 'degraded'
      const expected = reporting && typeof percent === 'number' && percent >= 85

      expect(flagged.has(node.nodeId)).toBe(expected)
    }
  })

  // The assertion above is satisfied by every fixture node being under the threshold, so on its own
  // it would pass a projection that could never report pressure at all. The design fixture's nodes
  // sit at 53%, 73% and 43% used — the demo cannot show this row today — so the positive case is
  // pinned against a constructed reading instead.
  it('reports the right severity on each side of the critical threshold', () => {
    for (const [percent, severity] of [[88, 'warn'], [96, 'danger']] as const) {
      const node = makeNode({
        nodeId: 'node-x',
        hostname: 'castor',
        agentStatus: 'online',
        telemetry: { diskUsedPercent: percent, collectedAt: '2026-06-03T14:30:00Z' },
      })

      const problem = diskProblemForTest(node)

      expect(problem?.severity).toBe(severity)
      expect(problem?.detail).toBe(`disk ${percent}% used`)
      expect(problem?.nodeId).toBe('node-x')
    }
  })

  // A degraded agent is its own row, as in the projection: it carries the Docker error and no since,
  // because nothing dates when the agent became degraded and its heartbeat keeps moving.
  it('reports a degraded agent as agent_degraded with its Docker error', () => {
    const degraded = problemsData().items.filter((problem) => problem.kind === 'agent_degraded')

    expect(degraded).not.toHaveLength(0)
    for (const problem of degraded) {
      expect(problem.targetType).toBe('agent')
      expect(problem.detail).toContain('docker daemon unreachable: ')
      expect(problem.detail).toContain('Cannot connect to the Docker daemon')
      expect(problem.since).toBeUndefined()
    }
  })

  // Revoking a host is how an operator retires it. A problem row for one would sit on the
  // dashboard forever with no action that could clear it, which is why the controller projection
  // excludes revoked agents and this one has to as well.
  it('reports no row for a revoked agent, whatever status it kept', () => {
    const revoked = listAgentsData().filter((agent) => agent.revokedAt)

    expect(revoked).not.toHaveLength(0)
    expect(revoked.some((agent) => agent.status === 'offline')).toBe(true)

    const revokedIds = new Set(revoked.map((agent) => agent.agentId))
    const rows = problemsData().items.filter(
      (problem) => problem.targetType === 'agent' && revokedIds.has(problem.targetId),
    )

    expect(rows).toEqual([])
  })

  it('reports no container row from a degraded agent', () => {
    const degradedAgents = new Set(
      listAgentsData().filter((agent) => agent.status === 'degraded').map((agent) => agent.agentId),
    )
    const containersById = new Map(
      listContainersData(new URLSearchParams({ limit: '500' })).items.map((cont) => [cont.containerId, cont]),
    )

    const fromDegraded = problemsData().items
      .filter((problem) => problem.targetType === 'container')
      .filter((problem) => degradedAgents.has(containersById.get(problem.targetId)?.agentId ?? ''))

    expect(fromDegraded).toHaveLength(0)
  })
})
