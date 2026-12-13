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
import type { JobTargetNode } from '@/api/maintenance'
import {
  allTargetNodesUnreachable,
  runStatusToOutcome,
  targetResultToOutcome,
  unreachableTargetNodes,
} from './maintenanceOutcome'

const online: JobTargetNode = { nodeId: 'n1', hostname: 'castor', agentState: 'online' }
const offline: JobTargetNode = { nodeId: 'n2', hostname: 'helios', agentState: 'offline' }

describe('target node reachability', () => {
  it('names the unreachable nodes of a job that dispatches', () => {
    const job = { type: 'digest_refresh' as const, targetNodes: [online, offline] }
    expect(unreachableTargetNodes(job)).toEqual([offline])
    expect(allTargetNodesUnreachable(job)).toBe(false)
    expect(allTargetNodesUnreachable({ ...job, targetNodes: [offline] })).toBe(true)
  })

  // A scan checks registries from the controller: the nodes it lists say where its workloads run,
  // and an offline one neither blocks it nor is skipped by it.
  it('never reports a scan as blocked by its nodes', () => {
    const scan = { type: 'scan' as const, targetNodes: [offline] }
    expect(unreachableTargetNodes(scan)).toEqual([])
    expect(allTargetNodesUnreachable(scan)).toBe(false)
  })

  it('reads an empty target list as not blocked', () => {
    expect(allTargetNodesUnreachable({ type: 'prune', targetNodes: [] })).toBe(false)
    expect(unreachableTargetNodes(undefined)).toEqual([])
  })
})

describe('maintenance outcomes of a run the shutdown cut short', () => {
  it('shows an interrupted run as its own outcome', () => {
    expect(runStatusToOutcome('interrupted')).toBe('interrupted')
  })

  it('names a target never sent and one left unanswered as themselves', () => {
    expect(targetResultToOutcome('not_started')).toBe('notStarted')
    expect(targetResultToOutcome('unresolved')).toBe('unresolved')
  })
})
