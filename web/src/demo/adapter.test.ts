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

import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest'
import type { components } from '@/api/types.gen'
import type { DLWorkloadForensics } from './dataset'

type DemoService = components['schemas']['Service'] & { forensics?: DLWorkloadForensics }

describe('demo adapter timestamps', () => {
  let adapter: typeof import('./adapter')

  beforeAll(async () => {
    vi.useFakeTimers()
    vi.setSystemTime('2026-08-17T10:00:00.000Z')
    adapter = await import('./adapter')
  })

  afterAll(() => {
    vi.useRealTimers()
  })

  it('keeps matching audit and timeline events chronologically aligned', () => {
    const services = adapter.listServicesData(new URLSearchParams()).items
    const traefik = services.find(service => service.name === 'traefik')
    const audit = adapter.listAuditData(new URLSearchParams()).events.find(
      event => event.targetName === 'traefik' && event.action === 'service.restart',
    )
    const timeline = traefik
      ? adapter.listServiceTimelineData(traefik.serviceId).items.find(entry => entry.action === 'service.restart')
      : undefined

    expect(audit).toBeDefined()
    expect(timeline).toBeDefined()
    if (!audit || !timeline) throw new Error('matching audit and timeline fixtures must exist')
    expect(Math.abs(new Date(audit.startedAt).getTime() - new Date(timeline.at).getTime())).toBeLessThanOrEqual(60_000)
  })

  it('shifts forensics windows while preserving their display format', () => {
    const traefik = adapter.listServicesData(new URLSearchParams()).items.find(
      service => service.name === 'traefik',
    ) as DemoService | undefined

    expect(traefik?.forensics?.lastStart).toBe('2026-08-14 09:41:02 UTC')
    expect(traefik?.forensics?.lastEnd).toBe('2026-08-14 09:42:51 UTC')
  })

  it('lists the prototype terminal sessions on their containers, aged as the prototype ages them', () => {
    const sessions = adapter.listTerminalSessionsData().items
    const age = (from: string, to: string | null | undefined) =>
      (new Date(to ?? '').getTime() - new Date(from).getTime()) / 60_000

    expect(sessions.map(session => session.containerName)).toEqual(['media-jellyfin-1', 'open-speed-test'])
    // Started 18m ago, last input 40s ago; started 2h ago, last input 26m ago.
    expect(age(sessions[0].startedAt, sessions[0].lastInputAt)).toBeCloseTo(17 + 20 / 60)
    expect(age(sessions[1].startedAt, sessions[1].lastInputAt)).toBe(94)
  })
})

// Demo mode mirrors the server's projection, and the server has no duplicate: a Compose app exists
// there only as containers. Projecting the dataset's Compose and standalone workloads from both
// their phantom service *and* their containers listed each one twice and counted both in the
// totals the filter bar shows.
describe('demo workloads projection', () => {
  let adapter: typeof import('./adapter')

  beforeAll(async () => {
    adapter = await import('./adapter')
  })

  it('projects every workload exactly once', () => {
    const items = adapter.listWorkloadsData(new URLSearchParams({ limit: '500' })).items
    const names = items.map(item => `${item.type}:${item.name}`)

    expect(new Set(names).size).toBe(names.length)

    const byName = new Map<string, number>()
    for (const item of items) byName.set(item.name, (byName.get(item.name) ?? 0) + 1)

    const duplicated = [...byName.entries()].filter(([, count]) => count > 1).map(([name]) => name)
    expect(duplicated).toEqual([])
  })

  // The Image & update card names the digest the registry resolved, for a container-backed workload
  // as for a Swarm service: the projection carries it from the same check as the update state.
  it('carries the remote digest the fixture declares, on every kind', async () => {
    const { DL } = await import('./dataset')
    const items = adapter.listWorkloadsData(new URLSearchParams({ limit: '500' })).items

    for (const name of ['traefik', 'jellyfin']) {
      const item = items.find(w => w.name === name)
      const fixture = DL.workloads.find(w => w.id === name)
      expect(fixture?.remote).toMatch(/^sha256:/)
      expect(item?.remoteDigest).toBe(fixture?.remote)
    }
  })

  it('reports Compose apps as Compose workloads, addressable by their encoded id', () => {
    const items = adapter.listWorkloadsData(new URLSearchParams({ limit: '500' })).items
    const compose = items.filter(item => item.type === 'compose')

    expect(compose.length).toBeGreaterThan(0)

    for (const item of compose) {
      expect(item.id.startsWith('cmp_')).toBe(true)
      expect(adapter.getWorkloadData(item.id)).toBeDefined()
    }
  })

  // v0.6 Phase 6 gave Compose workloads image status and a digest refresh, so the fixtures have to
  // exercise both ends of it: a project the node can refresh, and one it cannot. A demo that only
  // ever showed the action disabled would leave the phase's headline feature unreachable.
  it('offers a Compose refresh where the node reported a command, and says why elsewhere', () => {
    const compose = adapter.listWorkloadsData(new URLSearchParams({ limit: '500' })).items
      .filter(item => item.type === 'compose')

    const refreshable = compose.filter(item => !item.refreshBlockedReason)
    expect(refreshable.length).toBeGreaterThan(0)

    for (const item of refreshable) {
      // The command is what the confirmation shows, so an offered refresh must carry one, and it
      // must be pinned to this service at the instance count that is running.
      expect(item.refreshCommand).toBeDefined()
      expect(item.refreshCommand).toContain(item.name)
      expect(item.refreshCommand).toContain(`${item.name}=${item.replicasRunning}`)
    }

    const blocked = compose.filter(item => !!item.refreshBlockedReason)
    expect(blocked.length).toBeGreaterThan(0)

    for (const item of blocked) expect(item.refreshCommand).toBeUndefined()
  })

  // Demo mode is where the refusal path gets looked at, so it has to answer the way the endpoint
  // does: the projection's own sentence and a 409, never an "accepted" for something declined.
  it('answers a Compose refresh the way the endpoint would', async () => {
    const { ApiError } = await import('@/api/errors')

    const compose = adapter.listWorkloadsData(new URLSearchParams({ limit: '500' })).items
      .filter(item => item.type === 'compose')

    const refreshable = compose.find(item => !item.refreshBlockedReason)!
    expect(adapter.demoComposeRefreshData(refreshable.id).command)
      .toEqual(refreshable.refreshCommand)

    const blocked = compose.find(item => !!item.refreshBlockedReason)!

    try {
      adapter.demoComposeRefreshData(blocked.id)
      expect.unreachable('a blocked workload must not be accepted')
    } catch (err) {
      expect(err).toBeInstanceOf(ApiError)
      expect((err as InstanceType<typeof ApiError>).status).toBe(409)
      expect((err as InstanceType<typeof ApiError>).message).toBe(blocked.refreshBlockedReason)
    }
  })

  // A Compose workload carries image status like a Swarm service does as of Phase 6.2 — reporting
  // null for all of them would claim Runhold has no answer where it does.
  it('projects the image-policy state of a Compose workload', () => {
    const compose = adapter.listWorkloadsData(new URLSearchParams({ limit: '500' })).items
      .filter(item => item.type === 'compose')

    expect(compose.some(item => item.updateState === 'update-available')).toBe(true)
  })

  // Two live surfaces mint /workloads/{serviceId} links straight off the services list, so any
  // service the demo serves has to resolve as a workload — otherwise the command palette and the
  // dashboard's update cards land on "this workload no longer exists".
  it('resolves every service it serves as a workload', () => {
    for (const service of adapter.listServicesData(new URLSearchParams({ limit: '500' })).items) {
      expect(
        adapter.getWorkloadData(service.serviceId),
        'service ' + service.name + ' has no workload to link to',
      ).toBeDefined()
    }
  })

  it('counts what it returns', () => {
    const page = adapter.listWorkloadsData(new URLSearchParams({ limit: '500' }))

    expect(page.counts.all).toBe(page.total)
    expect(page.items).toHaveLength(page.total)
  })

  // The node detail lists what runs on one node through the server's node filter, so the demo has
  // to answer it the same way: by node ID, every kind of workload, a finished job included.
  it('filters by node across every kind, placing a finished job on its node', () => {
    const castor = adapter.listContainersData(new URLSearchParams({ limit: '500' })).items
      .find(c => c.name === 'open-speed-test')!.nodeId!
    const page = adapter.listWorkloadsData(new URLSearchParams({ node: castor, limit: '500' }))
    const names = page.items.map(item => item.name)

    expect(names).toEqual(expect.arrayContaining(['open-speed-test', 'backup-runner', 'api-gateway']))
    expect(page.total).toBe(page.items.length)
    for (const item of page.items) expect(item.nodes).toContain('castor')

    expect(page.items.find(item => item.name === 'backup-runner')?.status).toBe('complete')
  })
})

// Release detection is the one v0.7 signal the whole console reads — the workload badge, the detail
// panel, the Images tab, the dashboard row and the filter-bar chip all render the same object — so
// the fixtures have to carry it the way the API reports it.
describe('demo release fixtures', () => {
  let adapter: typeof import('./adapter')

  beforeAll(async () => {
    adapter = await import('./adapter')
  })

  it('shows the canonical case: a healthy workload, current on its reference, a newer major elsewhere', () => {
    const services = adapter.listServicesData(new URLSearchParams({ limit: '500' })).items
    const postgres = services.find(service => service.name === 'postgres')

    expect(postgres?.release?.status).toBe('major-available')
    expect(postgres?.release?.runningTag).toBe('16.2')
    expect(postgres?.release?.latestMajor).toBe('17.0')
    expect(postgres?.replicasRunning).toBe(postgres?.replicasDesired)
    // Current on its own reference with a newer major elsewhere reads major-available (D1).
    expect(postgres?.updateState).toBe('major-available')
  })

  it('gives one service a newer major, with both versions', () => {
    const services = adapter.listServicesData(new URLSearchParams({ limit: '500' })).items
    const onMajor = services.filter(service => service.release?.status === 'major-available')

    expect(onMajor.map(service => service.name).sort()).toEqual(['postgres', 'redis-cache'])
    const redis = onMajor.find(service => service.name === 'redis-cache')
    expect(redis?.release?.runningTag).toBe('7.2')
    expect(redis?.release?.latestMajor).toBe('7.4')
    expect(redis?.updateState).toBe('major-available')
  })

  // A failed check is a different answer from "nothing newer", and it is the one that exercises
  // the neutral pill and the failure copy. It also rides a Compose workload, the only path that
  // reaches ContainerWorkloadDetail's release panel.
  it('gives a Compose workload a failed release check', () => {
    const jellyfin = adapter.listWorkloadsData(new URLSearchParams({ limit: '500' })).items
      .find(item => item.name === 'jellyfin')

    expect(jellyfin?.type).toBe('compose')
    expect(jellyfin?.release?.status).toBe('check-failed')
    expect(jellyfin?.release?.failureClass).toBe('rate_limited')
  })

  // A newer minor never changes the update state — that is the whole reason the release object is
  // separate from it — so a fixture on one proves the two answers stay apart.
  it('gives another service a newer minor without touching its update state', () => {
    const services = adapter.listServicesData(new URLSearchParams({ limit: '500' })).items
    const qbittorrent = services.find(service => service.name === 'qbittorrent')

    expect(qbittorrent?.release?.status).toBe('minor-available')
    expect(qbittorrent?.release?.candidates.map(candidate => candidate.tag)).toEqual([
      '5.2.0',
      '5.1.5',
    ])
    expect(qbittorrent?.updateState).not.toBe('major-available')
  })

  // The controller reports a checked, up-to-date image as 'current', and the console shows that
  // as a pill; null would mean no check has answered, which is a different claim.
  it('reports a current workload as current, on the service and on the workload projection', () => {
    const services = adapter.listServicesData(new URLSearchParams({ limit: '500' })).items
    const workloads = adapter.listWorkloadsData(new URLSearchParams({ limit: '500' })).items

    expect(services.find(service => service.name === 'api-gateway')?.updateState).toBe('current')
    expect(workloads.find(item => item.name === 'coredns')?.updateState).toBe('current')
  })

  // Absent and 'none' are different claims, so a workload the fixtures say nothing about carries no
  // release object at all rather than one asserting the repository publishes nothing newer.
  it('carries the release onto the workload projection and the chip count', () => {
    const page = adapter.listWorkloadsData(new URLSearchParams({ limit: '500' }))
    const withRelease = page.items.filter(item => item.release)

    expect(withRelease.map(item => item.name).sort()).toEqual([
      'api-gateway', 'coredns', 'internal-api', 'jellyfin', 'open-speed-test',
      'postgres', 'prometheus', 'qbittorrent', 'rabbitmq', 'redis-cache', 'vault',
    ])
    // Only a status that names a newer version counts. Four of the eleven carry an answer that is
    // not one — two failed checks, a tag scheme the reader does not parse, and a digest-pinned
    // reference with no version to compare — and none of them is an available release.
    expect(page.counts.releasesAvailable).toBe(7)
  })

  it('filters the workload list by the New releases chip', () => {
    const filtered = adapter.listWorkloadsData(
      new URLSearchParams({ limit: '500', chip: 'newRelease' }),
    )

    expect(filtered.items.map(item => item.name).sort())
      .toEqual(['api-gateway', 'coredns', 'postgres', 'prometheus', 'qbittorrent', 'rabbitmq', 'redis-cache'])
  })

  // The chip counts exactly what the chip filters — a count taken one way and a list taken another
  // is how a filter comes to show three rows above a badge claiming seven.
  it('counts exactly the workloads the New releases chip returns', () => {
    const page = adapter.listWorkloadsData(new URLSearchParams({ limit: '500' }))
    const filtered = adapter.listWorkloadsData(
      new URLSearchParams({ limit: '500', chip: 'newRelease' }),
    )

    expect(page.counts.releasesAvailable).toBe(filtered.items.length)
  })

  // Each non-available status is an answer in its own right, and none of them may be read as a
  // release the operator could adopt.
  it.each([
    ['jellyfin', 'check-failed'],
    ['internal-api', 'check-failed'],
    ['open-speed-test', 'scheme-not-understood'],
    ['vault', 'digest-pinned'],
  ])('carries %s release status %s without counting it as available', (name, status) => {
    const filtered = adapter.listWorkloadsData(
      new URLSearchParams({ limit: '500', chip: 'newRelease' }),
    )
    const workload = adapter.listWorkloadsData(new URLSearchParams({ limit: '500' })).items
      .find(item => item.name === name)

    expect(workload?.release?.status).toBe(status)
    expect(filtered.items.map(item => item.name)).not.toContain(name)
  })

  // One reference has one answer. A tab that derived its own would disagree with the workload
  // surfaces about the same image, which is the contradiction the object exists to prevent.
  it.each([
    ['redis:7.2', 'major-available', '7.4', 'major-available'],
    // Current on its own reference, raised by the same overlay the controller applies before it
    // folds an image row across its users.
    ['postgres:16.2', 'major-available', '17.0', 'major-available'],
    // A newer minor never moves the update state, whatever it is.
    ['qbittorrent:5.1.4', 'minor-available', undefined, 'pinned'],
    ['ghcr.io/acme/internal-api:2.4', 'check-failed', undefined, 'auth-failed'],
  ])('reports the same answer for %s on the Images tab', (ref, status, latestMajor, updateState) => {
    const image = adapter.listImagesData().items.find(item => item.imageRef === ref)

    expect(image?.release?.status).toBe(status)
    expect(image?.release?.latestMajor).toBe(latestMajor)
    expect(image?.updateState).toBe(updateState)
  })

  // One reference, one answer, on both the row and the workload that uses it — including the
  // policy source, which a single active user reports as its own.
  it.each(['qbittorrent:5.1.4', 'ghcr.io/acme/internal-api:2.4'])(
    'agrees with the workload behind %s about its policy source',
    (ref) => {
      const image = adapter.listImagesData().items.find(item => item.imageRef === ref)
      const workload = adapter.listWorkloadsData(new URLSearchParams({ limit: '500' })).items
        .find(item => item.imageRef === ref)

      expect(image?.release?.policySource).toBe(workload?.release?.policySource)
      expect(image?.release?.status).toBe(workload?.release?.status)
    },
  )

  it('agrees with the workload surfaces about a reference they both report', () => {
    const image = adapter.listImagesData().items
      .find(item => item.imageRef === 'qbittorrent:5.1.4')
    const workload = adapter.listWorkloadsData(new URLSearchParams({ limit: '500' })).items
      .find(item => item.name === 'qbittorrent')

    expect(image?.release?.status).toBe(workload?.release?.status)
    expect(image?.release?.candidates.map(candidate => candidate.tag))
      .toEqual(workload?.release?.candidates.map(candidate => candidate.tag))
  })

  // DL is asserted into its type rather than parsed, so a fixture with a bad status or a missing
  // running tag would reach the UI with nothing to stop it.
  it('states every release fixture in the shape the API reports', () => {
    const statuses = new Set([
      'none', 'patch-available', 'minor-available', 'major-available',
      'scheme-not-understood', 'check-failed', 'digest-pinned', 'disabled',
    ])

    const releases = [
      ...adapter.listWorkloadsData(new URLSearchParams({ limit: '500' })).items,
      ...adapter.listImagesData().items,
    ].map(item => item.release).filter(release => release !== undefined)

    expect(releases.length).toBeGreaterThan(0)

    for (const release of releases) {
      expect(statuses).toContain(release.status)
      expect(release.runningTag).toBeTruthy()
      expect(Array.isArray(release.candidates)).toBe(true)
    }
  })
})

// The status endpoint the diagnostics popover renders. In demo it has to answer with real fixture
// facts, because that build is where the panel is looked at by eye.
describe('demo controller status', () => {
  let adapter: typeof import('./adapter')

  beforeAll(async () => {
    adapter = await import('./adapter')
  })

  it('reports a healthy controller with agent counts that match the fleet', () => {
    const status = adapter.controllerStatusData()
    const agents = adapter.listAgentsData()
    const live = agents.filter(agent => !agent.revokedAt)

    expect(status.db.ok).toBe(true)
    expect(status.agents?.total).toBe(live.length)
    expect(status.agents?.online).toBe(live.filter(agent => agent.status === 'online').length)
  })

  // Revoked is counted on its own and in nothing else, as the controller counts it: a retired host
  // is not part of the fleet, and reporting it as offline would show a permanent outage.
  it('counts a revoked agent separately from the fleet it has left', () => {
    const status = adapter.controllerStatusData()
    const agents = adapter.listAgentsData()
    const revoked = agents.filter(agent => agent.revokedAt)

    expect(revoked.length).toBeGreaterThan(0)
    expect(status.agents?.revoked).toBe(revoked.length)
    expect(status.agents?.offline).toBe(
      agents.filter(agent => !agent.revokedAt && agent.status === 'offline').length,
    )
  })

  // The section read empty for as long as the lookup matched a display label instead of a job id.
  it('reports the last scan, in the vocabulary the API uses', () => {
    const status = adapter.controllerStatusData()

    expect(status.lastScan).not.toBeNull()
    expect(['completed', 'partial', 'failed', 'skipped']).toContain(status.lastScan?.status)
    expect(status.lastScan?.finishedAt).toBeTruthy()
  })

  it('advertises the heartbeat interval the console measures overdue against', () => {
    expect(adapter.controllerStatusData().stream.heartbeatIntervalSeconds).toBe(15)
  })
})

describe('demo adapter nodes', () => {
  it('maps counts, capacity in IEC units, and the bound agent', async () => {
    const adapter = await import('./adapter')
    const node = adapter.listNodesData().find(item => item.cpuCount === 8)

    expect(node).toBeDefined()
    expect(node!.memBytes).toBe(32 * 1024 ** 3)
    expect(node!.serviceCount).toEqual(expect.any(Number))
    expect(node!.containerCount).toEqual(expect.any(Number))
    expect(node!.agentId).toBeTruthy()
  })

  it('answers inspect with the sanitized engine shape and a Runhold block', async () => {
    const adapter = await import('./adapter')
    const node = adapter.listNodesData()[0]
    const doc = adapter.inspectNodeData(node.nodeId)

    expect(doc).toMatchObject({ ServerVersion: node.engineVersion, NCPU: node.cpuCount, Swarm: { LocalNodeState: 'active' } })
    expect(doc).toHaveProperty('Runhold.agentStatus', node.agentStatus)
    expect(doc).not.toHaveProperty('HTTPProxy')
    expect(doc).not.toHaveProperty('Spec')
  })
})

// Refresh history comes from data.js, the same rows the prototype renders: a service's own runs,
// and an image's are the runs of every workload on that reference.
describe('demo refresh history', () => {
  it('maps a service\'s data.js runs, newest first', async () => {
    const adapter = await import('./adapter')
    const { serviceId } = await import('./adapter/mappers')
    const { relativeToISO } = await import('./time')
    const runs = adapter.listServiceRefreshHistoryData(serviceId('traefik')).items

    expect(runs.map(run => [run.outcome, run.actor, run.startedAt])).toEqual([
      ['applied', 'roberto', relativeToISO('2026-06-03 14:01')],
      ['skipped', 'scheduler', relativeToISO('2026-06-03 02:00')],
      ['failed', 'scheduler', relativeToISO('2026-06-02 02:00')],
    ])
    expect(runs[0]).toMatchObject({ targetType: 'service', imageRef: 'dhi.io/traefik:3', decision: 'applied' })
    expect(runs[2].failureDetail).toBe('dial tcp: lookup dhi.io: i/o timeout')
  })

  it('answers an empty history for a service data.js records no runs for', async () => {
    const adapter = await import('./adapter')
    const { serviceId } = await import('./adapter/mappers')

    expect(adapter.listServiceRefreshHistoryData(serviceId('prometheus'))).toEqual({ items: [], total: 0 })
  })

  it('lists an image\'s runs from the workloads on that reference', async () => {
    const adapter = await import('./adapter')

    expect(adapter.listImageRefreshHistoryData(encodeURIComponent('dhi.io/traefik:3')).total).toBe(3)
    expect(adapter.listImageRefreshHistoryData(encodeURIComponent('redis:7.2')).total).toBe(0)
  })
})

describe('demo container instance fields', () => {
  // The API fills a container's running digest from the repo digest the agent reports; without it
  // a Compose instance row has no digest to show.
  it('reads the running digest off the first repo digest', async () => {
    const { toContainer } = await import('./adapter/mappers')
    const { DL } = await import('./dataset')
    const jellyfin = DL.containers.find((c) => c.name === 'media-jellyfin-1')!

    expect(toContainer(jellyfin).imageDigest).toBe(jellyfin.repoDigests![0].split('@')[1])
    expect(toContainer({ ...jellyfin, repoDigests: [] }).imageDigest).toBeNull()
  })

  it('leaves the start unknown when data.js does not know it', async () => {
    const { toContainer } = await import('./adapter/mappers')
    const { DL } = await import('./dataset')
    const rabbitmq = DL.containers.find((c) => c.name === 'messaging-rabbitmq-1')!

    expect(rabbitmq.since).toBe('—')
    expect(toContainer(rabbitmq).startedAt).toBeNull()
  })

  // containers.md, Timing: a container starts after it is created, so Started is its own time.
  it('dates created and started apart when data.js gives both', async () => {
    const { toContainer } = await import('./adapter/mappers')
    const { DL } = await import('./dataset')
    const jellyfin = toContainer(DL.containers.find((c) => c.name === 'media-jellyfin-1')!)

    expect(Date.parse(jellyfin.startedAt!) - Date.parse(jellyfin.createdAt!)).toBe(3000)
  })
})

describe('demo resource consumers', () => {
  it('names the workloads data.js derives as consumers, and leaves the kind removable', async () => {
    const { toConfig } = await import('./adapter/mappers')
    const { DL } = await import('./dataset')
    const config = toConfig(DL.resources.configs.find((c) => c.name === 'traefik_static')!)

    expect(config.usedBy.map((c) => c.name)).toEqual(DL.consumersOf('config', 'traefik_static').map(({ w }) => w.id))
    expect(config).toMatchObject({ safeToRemove: 'in-use', removalEligible: true })
  })

  // data.js dates them as calendar days, which the demo shifts with its clock like any fixture date.
  it('dates configs and secrets on the day data.js names', async () => {
    const { toConfig, toSecret } = await import('./adapter/mappers')
    const { DL } = await import('./dataset')
    const { fixtureDateToISO } = await import('./time')

    const config = toConfig(DL.resources.configs.find((c) => c.name === 'traefik_static')!)
    const secret = toSecret(DL.resources.secrets.find((s) => s.name === 'vault_unseal_key')!)
    expect(config.createdAt).toBe(fixtureDateToISO('2026-05-22'))
    expect(secret.createdAt).toBe(fixtureDateToISO('2026-01-04'))
    expect(config.createdAt).not.toBeNull()
  })

  // Incomplete evidence is an unknown, never a safe zero.
  it('reports unknown safety where data.js cannot establish a count', async () => {
    const { toNetwork } = await import('./adapter/mappers')
    const { DL } = await import('./dataset')

    expect(toNetwork(DL.resources.networks.find((n) => n.name === 'helios_default')!).safeToRemove).toBe('unknown')
  })
})

describe('demo images', () => {
  async function imageOf(ref: string) {
    const { listImagesData } = await import('./adapter')
    return listImagesData().items.find(item => item.imageRef === ref)
  }

  // The running digest is always known locally; the remote one only when a check resolved it.
  it.each([
    ['redis:7.2', 'sha256:c4e8810ff…2a31', 'sha256:c4e8810ff…2a31'],
    ['dhi.io/traefik:3', 'sha256:e21097bb4…44a8', 'sha256:7c1d40a9f…b0e2'],
    ['qbittorrent:5.1.4', 'sha256:9f2a1c7b4…e4a0', null],
    ['ghcr.io/acme/internal-api:2.4', 'sha256:6612da09f…0c5e', null],
  ])('reads both digests of %s from data.js', async (ref, running, remote) => {
    expect(await imageOf(ref)).toMatchObject({ runningDigest: running, remoteDigest: remote })
  })

  it('reads the registry, policy source and size data.js states', async () => {
    expect(await imageOf('ghcr.io/acme/internal-api:2.4'))
      .toMatchObject({ registry: 'ghcr.io/acme', policySource: 'default', sizeBytes: 96e6 })
    expect(await imageOf('dhi.io/traefik:3')).toMatchObject({ registry: 'dhi.io', policySource: 'config' })
  })

  it('carries the registry\'s answer as the failed check\'s detail', async () => {
    expect(await imageOf('ghcr.io/acme/internal-api:2.4'))
      .toMatchObject({ failureClass: 'auth', failureDetail: '401 — token expired for ghcr.io/acme' })
    expect(await imageOf('redis:7.2')).toMatchObject({ failureClass: null, failureDetail: null })
  })

  // A skipped check has no time at all, and a failed one has a time but no success.
  it('dates only the checks that happened, and succeeds only the ones that resolved', async () => {
    const { DEMO_NOW } = await import('./time')
    const fourMinutesAgo = new Date(Date.parse(DEMO_NOW) - 4 * 60_000).toISOString()
    const sixMinutesAgo = new Date(Date.parse(DEMO_NOW) - 6 * 60_000).toISOString()

    expect(await imageOf('redis:7.2')).toMatchObject({ lastCheckAt: fourMinutesAgo, lastSuccessAt: fourMinutesAgo })
    expect(await imageOf('qbittorrent:5.1.4')).toMatchObject({ lastCheckAt: null, lastSuccessAt: null })
    expect(await imageOf('ghcr.io/acme/internal-api:2.4'))
      .toMatchObject({ lastCheckAt: sixMinutesAgo, lastSuccessAt: null })
  })

  it('names the workloads data.js derives as the reference\'s users', async () => {
    const { DL } = await import('./dataset')
    const image = await imageOf('redis:7.2')
    const users = DL.consumersOf('image', 'redis:7.2')

    expect(users.length).toBeGreaterThan(0)
    expect(image!.usedByServices.length + image!.usedByContainers.length).toBe(users.length)
  })
})

describe('demo audit export', () => {
  // The demo answers the export the way the server does: the whole filtered log, in the server's
  // columns, rather than the page the list would return.
  it('exports every matching event in the server columns', async () => {
    const { exportAuditData, listAuditData } = await import('./adapter/audit')
    const total = listAuditData(new URLSearchParams({ limit: '1' })).meta.total

    const csv = exportAuditData(new URLSearchParams({ limit: '1' }))
    const lines = csv.body.trimEnd().split('\r\n')
    expect(lines[0]).toBe('startedAt,endedAt,operationId,runId,trigger,actor,action,result,targetType,targetId,targetName,nodeId,errorDetails,outcome')
    expect(lines).toHaveLength(total + 1)
    expect(csv.filename).toMatch(/^runhold-audit-\d{8}T\d{6}Z\.csv$/)

    const ndjson = exportAuditData(new URLSearchParams({ format: 'ndjson' }))
    expect(ndjson.body.trimEnd().split('\n').map((line) => JSON.parse(line).operationId))
      .toEqual(listAuditData(new URLSearchParams({ limit: String(total) })).events.map((e) => e.operationId))
  })
})

// Created is a calendar date in data.js. At the fixture clock it must come back as that very date,
// midnight UTC, on the service and on the workload the console renders from it.
describe('demo Swarm creation date', () => {
  let adapter: typeof import('./adapter')

  beforeAll(async () => {
    const { FIXTURE_NOW } = await import('./time')
    vi.useFakeTimers()
    vi.setSystemTime(FIXTURE_NOW)
    vi.resetModules()
    adapter = await import('./adapter')
  })

  afterAll(() => {
    vi.useRealTimers()
    vi.resetModules()
  })

  it('maps traefik\'s data.js created date to its service and workload', () => {
    const service = adapter.listServicesData(new URLSearchParams()).items.find(s => s.name === 'traefik')
    expect(service?.createdAt).toBe('2026-04-02T00:00:00.000Z')

    const workload = adapter.listWorkloadsData(new URLSearchParams({ limit: '500' })).items.find(
      w => w.type === 'swarm' && w.name === 'traefik',
    )
    expect(workload?.createdAt).toBe('2026-04-02T00:00:00.000Z')
  })
})

describe('demo server info', () => {
  // Settings → Registries lists the configured private registry hosts: the ones the fixture's images
  // authenticate to, never a host no image comes from.
  it('configures the private registries the fixture images come from', async () => {
    const { getServerInfoData } = await import('./adapter/server')
    const { DL } = await import('./dataset')
    const imageHosts = new Set(DL.resources.images.map(image => image.registry.split('/')[0]))

    const hosts = getServerInfoData().registryHosts
    expect(hosts).toEqual(['dhi.io', 'ghcr.io'])
    for (const host of hosts ?? []) expect(imageHosts.has(host)).toBe(true)
  })
})
