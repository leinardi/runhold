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

import { describe, it, expect, onTestFinished, vi } from 'vitest'
import { Ban, CircleStop, Dot, Play, ScanSearch, ShieldOff, SkipForward, Trash2 } from '@lucide/vue'
import ActivityRow from './ActivityRow.vue'
import { mountWithI18n } from '@/test/mount'
import { routerLinkStub } from '@/test/stubs'
import type { AuditEvent } from '@/api/audit'

function event(overrides: Partial<AuditEvent> = {}): AuditEvent {
  return {
    operationId: 'op-1',
    trigger: 'manual',
    actor: 'roberto',
    targetType: 'service',
    targetId: 'svc-1',
    targetName: 'traefik',
    action: 'service.restart',
    result: 'success',
    startedAt: '2026-07-04T04:00:00Z',
    ...overrides,
  } as AuditEvent
}

function mountRow(props: { event: AuditEvent; compact?: boolean }) {
  return mountWithI18n(ActivityRow, { props, stubs: { RouterLink: routerLinkStub } })
}

describe('ActivityRow', () => {
  // Q-2: a feed is read by recency, so a row shows its age; the local date and time, zone named, is
  // its hover (activity-settings.md, Timestamp precision rules).
  it('shows its age, with the local date and time on hover', () => {
    const tz = process.env.TZ
    process.env.TZ = 'Asia/Tokyo'
    onTestFinished(() => {
      if (tz === undefined) delete process.env.TZ
      else process.env.TZ = tz
    })
    vi.useFakeTimers({ now: new Date('2026-07-04T05:00:00Z') })
    onTestFinished(() => {
      vi.useRealTimers()
    })
    const when = mountRow({ event: event() }).get('time.act-t')
    expect(when.text()).toBe('1h ago')
    expect(when.attributes('title')).toBe('Jul 4, 2026, 01:00:00 PM GMT+9')
  })

  // Every action the controller records has a glyph of its own — the map is typed by the API's
  // AuditAction enum — and only a name newer than this console falls back to the dot (QA-35).
  it.each([
    ['container.stop', CircleStop],
    ['network.remove', Trash2],
    ['config.remove', Trash2],
    ['job.run', Play],
    ['job.dry_run', ScanSearch],
    ['refresh.skipped', SkipForward],
    ['prune.protect_override', ShieldOff],
    ['agent.revoke', Ban],
    ['some.future_action', Dot],
  ])('draws %s with its own icon', (action, icon) => {
    const wrapper = mountRow({ event: event({ action }) })

    expect(wrapper.get('.act-ic').findComponent(icon).exists()).toBe(true)
  })

  it('a job event with a runId jumps to the job\'s run report, scoped by runId', () => {
    const wrapper = mountRow({
      event: event({ targetType: 'job', targetId: 'digest-refresh', runId: 'run-1', action: 'job.run' }),
    })

    const link = wrapper.find('.act-jump')
    expect(link.attributes('href')).toBe('/maintenance/digest-refresh?runId=run-1')
    expect(link.attributes('title')).toBe('View run report')
  })

  // The jump opens the row's subject. A subject with no page of its own gets no link at all: an
  // arrow that lands back on the list the row is already in is a dead affordance.
  it.each([
    ['a service', { targetType: 'service', targetId: 'svc-1', targetName: 'traefik' }, '/workloads/svc-1', 'Open workload traefik'],
    ['a Compose service', { targetType: 'compose_service', targetId: 'cmp_abc', targetName: 'media/web' }, '/workloads/cmp_abc', 'Open workload media/web'],
    ['a container', { targetType: 'container', targetId: 'ctr-9', targetName: 'api-1' }, '/containers/ctr-9', 'Open container api-1'],
    ['a node', { targetType: 'node', targetId: 'node-a', targetName: 'castor' }, '/nodes/node-a', 'Open node castor'],
  ])('%s event opens its own page', (_label, overrides, href, title) => {
    const wrapper = mountRow({ event: event(overrides as Partial<AuditEvent>) })

    const link = wrapper.find('.act-jump')
    expect(link.attributes('href')).toBe(href)
    expect(link.attributes('title')).toBe(title)
  })

  // QA-164: a preview is never saved, so the controller records it with no run ID and the row
  // offers no report; a saved dry run, such as a scheduled scan, keeps its link.
  it('offers a run report for a saved dry run, and none for a preview', () => {
    const dryRun = { action: 'job.dry_run', targetType: 'job', targetId: 'image-scan', targetName: 'image-scan' } as Partial<AuditEvent>

    expect(mountRow({ event: event({ ...dryRun, runId: 'run-9' }) }).get('a').attributes('aria-label')).toBe('View run report')
    expect(mountRow({ event: event(dryRun) }).find('a').exists()).toBe(false)
  })

  it('names the subject by id when it has no name', () => {
    const wrapper = mountRow({ event: event({ targetName: null, targetId: 'svc-1' }) })

    expect(wrapper.get('.act-jump').attributes('title')).toBe('Open workload svc-1')
  })

  it.each([
    ['a job with no run', { targetType: 'job', targetId: 'digest-refresh', action: 'job.skip' }],
    ['an agent token', { targetType: 'agent_token', targetId: 'tok-1' }],
    ['an agent', { targetType: 'agent', targetId: 'agent-1' }],
  ])('%s gets no jump link', (_label, overrides) => {
    const wrapper = mountRow({ event: event(overrides as Partial<AuditEvent>) })

    expect(wrapper.find('.act-jump').exists()).toBe(false)
  })

  it('a compact row renders no jump link', () => {
    const wrapper = mountRow({ event: event(), compact: true })

    expect(wrapper.find('.act-jump').exists()).toBe(false)
  })

  // The detail cell is what an operator scans, and until now it said only the target type and the
  // trigger — the same two words on every row. Each kind of outcome renders its own phrase.
  it.each([
    [
      'a rolling service restart',
      { kind: 'lifecycle', lifecycle: { op: 'restart', objectKind: 'service', mode: 'rolling' } },
      'rolling restart',
    ],
    [
      'a removal, with what was removed',
      { kind: 'lifecycle', lifecycle: { op: 'remove', objectKind: 'container', priorState: 'exited' } },
      'removed stopped container',
    ],
    [
      'a digest refresh',
      {
        kind: 'digest',
        digest: { change: 'refreshed', to: `sha256:${'b'.repeat(64)}` },
      },
      'updated to sha256:bbbbbbbbb…bbbb',
    ],
    [
      'a prune',
      { kind: 'prune', prune: { reclaimedBytes: 1_840_000_000, removed: 12 } },
      'reclaimed 1.8 GB · 12 removed',
    ],
    [
      'a job run',
      { kind: 'run', run: { scanned: 4, updated: 1, skipped: 3, failed: 0 } },
      '4 scanned · 1 updated · 3 skipped · 0 failed',
    ],
    [
      'a refusal, with the phase as its prefix',
      { kind: 'reason', reason: { phase: 'preflight', reason: 'auth-failed' } },
      'Refused before anything ran: registry authentication failed',
    ],
    [
      'a terminal session',
      { kind: 'terminal', terminal: { event: 'start', node: 'pollux', custom: true } },
      'session accepted on pollux · custom command',
    ],
    [
      'a failure the agent reported as a timeout',
      { kind: 'error', error: { code: 'timeout' } },
      'timed out',
    ],
  ])('renders the phrase for %s', (_label, outcome, expected) => {
    const wrapper = mountRow({
      event: event({ outcome: outcome as AuditEvent['outcome'] }),
    })

    expect(wrapper.find('.act-detail').text()).toBe(expected)
  })

  // The same code means two different things. An exchange the agent never answered settles
  // indeterminate, and that is the row that has to say the outcome is unknown — the one place an
  // operator must not read "it failed" and move on.
  it('says the outcome is unknown only when the result is indeterminate', () => {
    const wrapper = mountRow({
      event: event({
        result: 'indeterminate',
        outcome: { kind: 'error', error: { code: 'timeout' } } as AuditEvent['outcome'],
      }),
    })

    expect(wrapper.find('.act-detail').text()).toBe('timed out — outcome unknown')
  })

  // A slug the frontend has no key for still says something: the backend's vocabulary grows on its
  // own schedule, and a blank cell would be the worst answer to a new refusal reason.
  it('names a reason slug it has no key for', () => {
    const wrapper = mountRow({
      event: event({
        outcome: { kind: 'reason', reason: { phase: 'preflight', reason: 'config-hash-drift' } } as AuditEvent['outcome'],
      }),
    })

    expect(wrapper.find('.act-detail').text()).toBe(
      'Refused before anything ran: reason: config-hash-drift',
    )
  })

  // The three rungs of the fallback chain, in order.
  it('falls back to the error when there is no outcome', () => {
    const wrapper = mountRow({
      event: event({ result: 'failure', errorDetails: 'no such container' }),
    })

    expect(wrapper.find('.act-detail').text()).toBe('no such container')
  })

  it('falls back to the target type and trigger on a row written before outcomes existed', () => {
    const wrapper = mountRow({ event: event() })

    expect(wrapper.find('.act-detail').text()).toBe('service · manual')
  })

  it('falls back rather than rendering half a phrase for a kind it does not know', () => {
    const wrapper = mountRow({
      event: event({
        errorDetails: 'something the agent said',
        outcome: { kind: 'teleported' } as unknown as AuditEvent['outcome'],
      }),
    })

    expect(wrapper.find('.act-detail').text()).toBe('something the agent said')
  })
})
