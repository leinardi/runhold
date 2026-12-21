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
import type { JobTargetNode, MaintenanceRun } from '@/api/maintenance'
import { appT } from '@/test/i18n'
import { inLocale } from '@/test/inLocale'
import {
  allTargetNodesUnreachable,
  runCountsLine,
  runStatusToOutcome,
  runSummaryLine,
  targetResultToOutcome,
  triggerLabel,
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

describe('a run in words', () => {
  function run(over: Partial<MaintenanceRun>, updated = 1, failed = 2, skipped = 1): MaintenanceRun {
    return { jobType: 'digest_refresh', dryRun: false, summary: { scanned: 21, updated, failed, skipped }, ...over } as MaintenanceRun
  }

  it('says who or what started it', () => {
    expect(triggerLabel(appT, { trigger: 'schedule', actor: 'system' })).toBe('Scheduled')
    expect(triggerLabel(appT, { trigger: 'api_token', actor: 'ci' })).toBe('API token · ci')
    expect(triggerLabel(appT, { trigger: 'manual', actor: 'ada' })).toBe('Manual · ada')
  })

  it('counts every outcome in the report, and only the telling ones in a list', () => {
    expect(runCountsLine(appT, run({}))).toBe('21 checked · 1 refreshed · 1 skipped · 2 failed')
    expect(runSummaryLine(appT, run({}))).toBe('1 refreshed · 2 failed')
    expect(runSummaryLine(appT, run({}, 0, 0))).toBe('1 skipped')
    expect(runSummaryLine(appT, run({}, 0, 0, 0))).toBeNull()
    expect(runCountsLine(appT, run({ summary: undefined }))).toBeNull()
  })

  it('names what a run of each kind did, or would do', () => {
    const first = (over: Partial<MaintenanceRun>) => runSummaryLine(appT, run(over, 3, 0))
    expect(first({ dryRun: true })).toBe('3 would refresh')
    expect(first({ jobType: 'prune' })).toBe('3 pruned')
    expect(first({ jobType: 'prune', dryRun: true })).toBe('3 would prune')
  })

  it('agrees the verb with its own count in Italian', () => {
    inLocale('it', () => {
      expect(runCountsLine(appT, run({}))).toBe('21 controllati · 1 aggiornato · 1 saltato · 2 non riusciti')
      expect(triggerLabel(appT, { trigger: 'schedule', actor: 'system' })).toBe('Pianificata')
    })
  })
})
