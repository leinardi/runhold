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
      ? adapter.listServiceTimelineData(traefik.serviceId).items.find(entry => entry.action.includes('service_restart recorded'))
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

    expect(traefik?.forensics?.lastStart).toBe('2026-08-14 09:16:02 UTC')
    expect(traefik?.forensics?.lastEnd).toBe('2026-08-14 09:17:51 UTC')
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

  it('reports Compose apps as Compose workloads, addressable by their encoded id', () => {
    const items = adapter.listWorkloadsData(new URLSearchParams({ limit: '500' })).items
    const compose = items.filter(item => item.type === 'compose')

    expect(compose.length).toBeGreaterThan(0)

    for (const item of compose) {
      expect(item.id.startsWith('cmp_')).toBe(true)
      expect(adapter.getWorkloadData(item.id)).toBeDefined()
    }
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
})
