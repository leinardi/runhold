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


import { describe, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import type { AuditEvent } from '@/api/audit'
import NodeEventsCard from './NodeEventsCard.vue'
import { mountWithQuery } from '@/test/mountQuery'

const mocks = vi.hoisted(() => ({ events: [] as unknown[] }))

vi.mock('@/api/audit', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/audit')>()),
  listAuditEvents: vi.fn(() => Promise.resolve({ events: mocks.events, nextCursor: null })),
}))

function event(overrides: Partial<AuditEvent>): AuditEvent {
  return {
    operationId: overrides.action ?? 'op',
    trigger: 'manual',
    actor: 'roberto',
    targetType: 'container',
    targetId: 'c-1',
    action: 'container.stop',
    result: 'success',
    startedAt: '2026-11-29T10:00:00Z',
    ...overrides,
  } as AuditEvent
}

// QA-171: the card read "removed network" and "stopped running container", naming neither the
// action nor what it acted on, which this page does not imply the way a workload's page does.
describe('NodeEventsCard', () => {
  it('names each event by its action and target, then the phrase Activity shows', async () => {
    mocks.events = [
      event({ action: 'container.stop', targetName: 'media-web-1', errorDetails: 'stopped running container' }),
      event({ action: 'node.prune', targetType: 'node', targetId: 'n-1', targetName: 'castor', errorDetails: 'would reclaim 1 GB' }),
      event({ action: 'network.remove', targetType: 'network', targetId: 'net-a', targetName: undefined }),
    ]
    const wrapper = mountWithQuery(NodeEventsCard, { props: { nodeId: 'n-1', isOffline: false, lastSeenAt: null } })
    await flushPromises()

    expect(wrapper.findAll('.tl-row .tx').map((row) => row.text())).toEqual([
      'container.stop media-web-1 · stopped running container',
      'node.prune · would reclaim 1 GB',
      'network.remove net-a',
    ])
  })

  // QA-209: a terminal start's phrase named the node it was accepted on, this page's own node.
  it('does not name the node a terminal session was accepted on', async () => {
    mocks.events = [
      event({
        action: 'terminal.start',
        targetName: 'rhlab-sh',
        outcome: { kind: 'terminal', terminal: { event: 'start', node: 'castor' } },
      } as Partial<AuditEvent>),
    ]
    const wrapper = mountWithQuery(NodeEventsCard, { props: { nodeId: 'n-1', isOffline: false, lastSeenAt: null } })
    await flushPromises()

    expect(wrapper.get('.tl-row .tx').text()).toBe('terminal.start rhlab-sh · session accepted')
  })
})
