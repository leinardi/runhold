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

import { describe, it, expect } from 'vitest'

import { listAuditData } from '@/demo/adapter/audit'
import { listJobsData } from '@/demo/adapter/maintenance'
import { getWorkloadData, listWorkloadsData } from '@/demo/adapter/workloads'
// AuditEvent comes from the adapter's own mappers, which is where the adapter takes it from too.
// The same name is also exported by @/api/audit, and importing it from both here would make the
// pair ambiguous to resolve.
import { auditId, containerId, nodeId, serviceId, type AuditEvent } from '@/demo/adapter/mappers'
import { DL } from '@/demo/dataset'
import { auditDetailText } from '@/lib/auditOutcome'
import type { Translate } from '@/lib/translate'
import { makeTestI18n } from '@/test/i18n'

function events(): AuditEvent[] {
  return listAuditData(new URLSearchParams({ limit: '200' })).events as AuditEvent[]
}

function byAction(action: string): AuditEvent {
  const found = events().find((e) => e.action === action)
  expect(found, `no demo audit event for ${action}`).toBeDefined()

  return found!
}

describe('demo audit adapter', () => {
  // The same search the server runs: stored fields, any case, counted over every event.
  it('searches the stored fields for q, the total included', () => {
    const sample = events().find((e) => e.targetId.length > 6)!
    const part = sample.targetId.slice(1, 6).toUpperCase()
    const found = listAuditData(new URLSearchParams({ q: ` ${part} `, limit: '200' }))

    expect(found.events.length).toBeGreaterThan(0)
    const stored = (e: AuditEvent) => [e.actor, e.action, e.targetType, e.targetId, e.targetName, e.nodeId,
      e.operationId, e.runId, e.errorDetails].join('\n').toLowerCase()
    expect(found.events.map((e) => e.operationId)).toContain(sample.operationId)
    expect((found.events as AuditEvent[]).every((e) => stored(e).includes(part.toLowerCase()))).toBe(true)
    expect(found.meta.total).toBe(found.events.length)
    expect(listAuditData(new URLSearchParams({ q: 'no event says this' })).meta.total).toBe(0)
  })

  // The fixtures speak the product's own dotted action vocabulary. The target type used to be
  // guessed from an action's underscore prefix, so every dotted action resolved to a service — and
  // the id resolver guessed again on its own, minting a service id for a container.
  it.each([
    ['container.remove', 'container', containerId],
    ['node.prune', 'node', nodeId],
    ['service.restart', 'service', serviceId],
  ])('%s resolves to a %s target, with the id that kind is addressed by', (action, targetType, id) => {
    const event = byAction(action)

    expect(event.targetType).toBe(targetType)
    expect(event.targetId).toBe(id(event.targetName!))
  })

  // A job is addressed by its own name, not by a hash of it, and that name has to be a job this
  // demo has: the run report link and the target_id filter are both built from it, so a fixture
  // naming the design-system's human id groups with nothing and opens nothing.
  it('addresses a job run by a job name this demo serves', () => {
    const event = events().find((e) => e.action === 'job.run' && !e.runId)
    const names = listJobsData().items.map((job) => job.name)

    expect(event?.targetType).toBe('job')
    expect(event?.targetId).toBe(event?.targetName)
    expect(names).toContain(event?.targetId)
  })

  // A Compose target is named "project/service" but addressed by the workload it is, so the id has
  // to be the workload's cmp_ id: the row's jump opens that page, and the page's Recent activity looks
  // the refresh up by it.
  it('maps a Compose refresh to its own target type, addressed by its workload', () => {
    const event = events().find((e) => e.targetType === 'compose_service')
    const jellyfin = (listWorkloadsData(new URLSearchParams({ limit: '200' })).items as { id: string; name: string }[])
      .find((w) => w.name === 'jellyfin')

    expect(event?.action).toBe('compose.image_digest_refresh')
    expect(event?.targetName).toBe('media/jellyfin')
    expect(event?.targetId).toBe(jellyfin?.id)
    expect(getWorkloadData(event?.targetId ?? '')?.name).toBe('jellyfin')
  })

  // Collapsing everything that was not "ok" to partial meant demo mode could never show a real
  // failure or an unresolved outcome — the two rows an operator most needs to recognize.
  it.each([
    ['failure', 'api-gateway.1.g1a7e3'],
    ['indeterminate', 'payments'],
  ])('keeps a %s result rather than collapsing it', (result, targetName) => {
    const event = events().find((e) => e.targetName === targetName)

    expect(event?.result).toBe(result)
  })

  // Without the outcome the demo Activity column would fall back to the target type and trigger,
  // which is the state this whole milestone replaced.
  it('carries the structured outcome each row renders its phrase from', () => {
    const restart = byAction('service.restart')

    expect(restart.outcome?.kind).toBe('lifecycle')
    expect(restart.outcome?.lifecycle?.mode).toBe('rolling')
  })

  it('renders every fixture row from an outcome, with none left blank', () => {
    const fixtureRows = events().filter((e) => !e.runId)
    const withoutOutcome = fixtureRows.filter((e) => !e.outcome)

    expect(withoutOutcome.map((e) => e.action)).toEqual([])
  })

  // The kit renders its own `detail` string, the console renders the outcome beside it, and the
  // fixture header claims the two are the same sentence. They drift silently otherwise — a digest
  // one character too long reads as a different abbreviation and as nothing the backend would
  // have stored.
  it('renders each row to the detail string its fixture claims', () => {
    const t = makeTestI18n().global.t as unknown as Translate
    const byOperation = new Map(events().map((e) => [e.operationId, e]))

    const paired = DL.activity
      .map((row, index) => ({ row, event: byOperation.get(auditId(index)) }))
      .filter((pair): pair is { row: (typeof DL.activity)[number], event: AuditEvent } => pair.event !== undefined)

    // Without this the comparison below would pass by comparing nothing.
    expect(paired).toHaveLength(DL.activity.length)

    const drifted = paired
      .filter(({ row, event }) => auditDetailText(t, event) !== row.detail)
      .map(({ row, event }) => `${row.action}: rendered "${auditDetailText(t, event)}", fixture says "${row.detail}"`)

    expect(drifted).toEqual([])
  })
})

// data.js carries the job.run event the controller records for each maintenance run, and its run
// id has to be the one the maintenance adapter serves, or the run-report jump opens nothing.
describe('demo job.run events', () => {
  it('records one job.run per maintenance run, linked to that run', async () => {
    const { listJobsData, listMaintenanceRunsData } = await import('@/demo/adapter/maintenance')
    // Every run is in its job's own history; the unfiltered list is only the kit's Recent runs.
    const runs = listJobsData().items.flatMap(job =>
      listMaintenanceRunsData(new URLSearchParams({ jobName: job.name, limit: '200' })).items)
    const jobRuns = events().filter(e => e.action === 'job.run' && e.runId)

    expect(jobRuns.map(e => e.runId).sort()).toEqual(runs.map(r => r.runId).sort())
    for (const event of jobRuns) {
      const run = runs.find(r => r.runId === event.runId)
      expect(event).toMatchObject({ targetType: 'job', targetId: run?.jobName, actor: run?.actor, trigger: run?.trigger })
    }
  })
})

// Recent runs is the kit's own cross-job list, and each row is a run its job's history serves.
describe('demo recent runs', () => {
  it('lists data.js\'s maintenanceRuns, newest first, each resolved to its history run', async () => {
    const { listMaintenanceRunsData, getMaintenanceRunData } = await import('@/demo/adapter/maintenance')
    const { DL } = await import('@/demo/dataset')
    const recent = listMaintenanceRunsData(new URLSearchParams({ limit: '20' })).items

    expect(recent).toHaveLength(DL.maintenanceRuns.length)
    expect(recent.map(run => run.jobName))
      .toEqual(['image-scan', 'digest-refresh', 'image-scan', 'digest-refresh', 'prune'])
    expect(recent.map(run => run.status))
      .toEqual(['partial', 'failed', 'completed', 'completed', 'completed'])
    for (const run of recent) expect(getMaintenanceRunData(run.runId)?.jobName).toBe(run.jobName)
  })

  // The runner records every scan run as a dry run; a monitor-only scan never refreshed anything.
  it('records the scan runs as dry runs, and only those', async () => {
    const { listJobsData, listMaintenanceRunsData } = await import('@/demo/adapter/maintenance')
    const runs = listJobsData().items.flatMap(job =>
      listMaintenanceRunsData(new URLSearchParams({ jobName: job.name, limit: '200' })).items)

    expect(runs.filter(run => run.dryRun).map(run => run.jobType))
      .toEqual(runs.filter(run => run.jobType === 'scan').map(run => run.jobType))
    expect(runs.some(run => run.jobType === 'scan')).toBe(true)
  })
})

// The job page's registry-auth signal reads the runner's own detail text off the last run.
describe('demo registry-auth run targets', () => {
  it('reports the failed-auth target with the detail the runner records', async () => {
    const { listJobsData, getMaintenanceRunData } = await import('@/demo/adapter/maintenance')
    const { registryAuthFailures } = await import('@/lib/maintenanceOutcome')
    const job = listJobsData().items.find(item => item.name === 'digest-refresh')
    const lastRun = getMaintenanceRunData(job!.lastRun!.runId)

    expect(lastRun?.targets?.find(target => target.targetName === 'internal-api')?.detail)
      .toBe('registry auth failed')
    expect(registryAuthFailures(lastRun?.targets).map(target => target.targetName)).toEqual(['internal-api'])
  })

  // The job page finds the Images record a failing target's registry is read from by this reference.
  it('names each target\'s image by its workload\'s declared reference', async () => {
    const { listJobsData, getMaintenanceRunData } = await import('@/demo/adapter/maintenance')
    const job = listJobsData().items.find(item => item.name === 'digest-refresh')
    const lastRun = getMaintenanceRunData(job!.lastRun!.runId)

    expect(lastRun?.targets?.find(target => target.targetName === 'internal-api')?.image)
      .toBe('ghcr.io/acme/internal-api:2.4')
  })
})
