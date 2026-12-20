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

import type { AuditEvent, AuditOutcome } from '@/api/audit'
import { auditDetailText, auditOutcomePhrase, reasonLabel } from '@/lib/auditOutcome'
import { appT } from '@/test/i18n'
import { inLocale } from '@/test/inLocale'

// A translator that returns the key and its values rather than English. What matters here is which
// key each arm chooses and which values it passes — the English itself lives in the locale file and
// is asserted where the row is rendered, in ActivityRow.test.ts.
function keys(key: string, named?: Record<string, unknown>): string {
  if (!named || Object.keys(named).length === 0) return key

  const values = Object.entries(named)
    .map(([name, value]) => `${name}=${String(value)}`)
    .join(',')

  return `${key}(${values})`
}

function phrase(outcome: unknown, result?: string): string {
  return auditOutcomePhrase(keys, outcome as AuditOutcome, result)
}

describe('auditOutcomePhrase', () => {
  it('renders a rolling restart without an object, since the mode is the whole phrase', () => {
    expect(
      phrase({ kind: 'lifecycle', lifecycle: { op: 'restart', objectKind: 'service', mode: 'rolling' } }),
    ).toBe('activity.outcome.lifecycle.rollingRestart')
  })

  it('names what was removed, including the state it was in', () => {
    expect(
      phrase({
        kind: 'lifecycle',
        lifecycle: { op: 'remove', objectKind: 'container', priorState: 'exited' },
      }),
    ).toBe(
      'activity.outcome.lifecycle.removed(object=activity.outcome.lifecycle.statefulObject(state=activity.outcome.priorState.stopped,object=activity.outcome.object.container))',
    )
  })

  // "removed unknown container" says less than "removed container": an unknown state is dropped
  // rather than named.
  it('omits an unknown prior state', () => {
    expect(
      phrase({
        kind: 'lifecycle',
        lifecycle: { op: 'remove', objectKind: 'container', priorState: 'unknown' },
      }),
    ).toBe('activity.outcome.lifecycle.removed(object=activity.outcome.object.container)')
  })

  it('renders a digest refresh with both digests when both are known', () => {
    const from = `sha256:${'a'.repeat(64)}`
    const to = `sha256:${'b'.repeat(64)}`

    expect(phrase({ kind: 'digest', digest: { change: 'refreshed', from, to } })).toBe(
      'activity.outcome.digest.refreshedFromTo(from=sha256:aaaaaaaaa…aaaa,to=sha256:bbbbbbbbb…bbbb)',
    )
  })

  it('adds the instance tally to a mixed refresh', () => {
    expect(
      phrase({
        kind: 'digest',
        digest: { change: 'mixed', instances: { total: 3, refreshed: 2, settled: 1 } },
      }),
    ).toBe(
      'activity.outcome.digest.mixed · activity.outcome.digest.instances(refreshed=2,total=3)',
    )
  })

  // A prune that found nothing says so, rather than "reclaimed 0 B · 0 removed".
  it.each([
    [false, 'activity.outcome.prune.nothingRemoved'],
    [true, 'activity.outcome.prune.nothingToPrune'],
  ])('says nothing happened when a prune (dryRun=%s) reclaimed nothing', (dryRun, expected) => {
    expect(phrase({ kind: 'prune', prune: { dryRun, reclaimedBytes: 0, removed: 0 } })).toBe(expected)
  })

  // A dry run removed nothing, so neither half of its phrase may say it did (QA-37).
  it('renders a dry-run prune as what it would reclaim and remove', () => {
    expect(
      phrase({ kind: 'prune', prune: { dryRun: true, reclaimedBytes: 2_000_000, removed: 3, protectedSkipped: 1 } }),
    ).toBe(
      'activity.outcome.prune.wouldReclaim(bytes=2.0 MB) · activity.outcome.prune.wouldRemove(count=3) · activity.outcome.prune.protectedSkipped(count=1)',
    )
  })

  it('renders a real prune as what it reclaimed and removed', () => {
    expect(
      phrase({ kind: 'prune', prune: { dryRun: false, reclaimedBytes: 2_000_000, removed: 3 } }),
    ).toBe('activity.outcome.prune.reclaimed(bytes=2.0 MB) · activity.outcome.prune.removed(count=3)')
  })

  it('renders a run as its four counts', () => {
    expect(phrase({ kind: 'run', run: { scanned: 4, updated: 1, skipped: 3, failed: 0 } })).toBe(
      'activity.outcome.run.counts(scanned=4,updated=1,skipped=3,failed=0)',
    )
  })

  // The run's "updated" count of a dry run is what a real run would have updated.
  it('renders a dry run\'s counts as what it would update', () => {
    expect(phrase({ kind: 'run', run: { dryRun: true, scanned: 4, updated: 1, skipped: 3, failed: 0 } })).toBe(
      'activity.outcome.run.dryRun · activity.outcome.run.countsDryRun(scanned=4,updated=1,skipped=3,failed=0)',
    )
  })

  it('prefixes a reason with the phase it was decided in', () => {
    expect(phrase({ kind: 'reason', reason: { phase: 'blocked', reason: 'quarantined' } })).toBe(
      'activity.outcome.phase.blocked activity.outcome.reason.quarantined',
    )
  })

  it('appends the registry a decision concerned', () => {
    expect(
      phrase({
        kind: 'reason',
        reason: { phase: 'preflight', reason: 'auth-failed', registryHost: 'registry.local:5000' },
      }),
    ).toBe(
      'activity.outcome.phase.preflight activity.outcome.reason.authFailed · activity.outcome.reason.registryHost(host=registry.local:5000)',
    )
  })

  it('renders an accepted terminal session, never an opened shell', () => {
    expect(phrase({ kind: 'terminal', terminal: { event: 'start', node: 'pollux', custom: true } })).toBe(
      'activity.outcome.terminal.acceptedOn(node=pollux) · activity.outcome.terminal.custom',
    )
  })

  it('renders a session end with its duration and exit status', () => {
    expect(
      phrase({ kind: 'terminal', terminal: { event: 'end', durationMs: 244_000, exitCode: 0 } }),
    ).toBe(
      'activity.outcome.terminal.endedAfter(duration=4m) · activity.outcome.terminal.exit(code=0)',
    )
  })

  // -1 is the agent's own "the process never ran". Rendering it as exit status -1 would describe a
  // status nothing produced.
  it('reports a process that never ran rather than exit -1', () => {
    expect(phrase({ kind: 'terminal', terminal: { event: 'end', exitCode: -1 } })).toBe(
      'activity.outcome.terminal.ended · activity.outcome.terminal.noExit',
    )
  })

  it('leaves the exit status out when none was reported', () => {
    expect(phrase({ kind: 'terminal', terminal: { event: 'end', durationMs: 5_000 } })).toBe(
      'activity.outcome.terminal.endedAfter(duration=5s)',
    )
  })

  it('renders an error with its status and reason', () => {
    expect(phrase({ kind: 'error', error: { code: 'timeout', status: 401, reason: 'auth-failed' } })).toBe(
      'activity.outcome.error.status(status=401) · activity.outcome.error.timeout · activity.outcome.reason.authFailed',
    )
  })

  // The code `timeout` is written both by the controller's own exchange timeout, which settles
  // indeterminate, and by an agent that answered failure with that code. Only the first leaves the
  // outcome unknown, and the row's result is the only thing that tells them apart.
  it.each([
    ['indeterminate', 'activity.outcome.error.timeoutUnknown'],
    ['failure', 'activity.outcome.error.timeout'],
  ])('renders a %s timeout as %s', (result, expected) => {
    expect(phrase({ kind: 'error', error: { code: 'timeout' } }, result)).toBe(expected)
  })

  // A mutation whose agent went away after it was sent settles indeterminate: whether it took
  // effect is unknown. A read that ended the same way is a plain failure.
  it.each([
    ['indeterminate', 'activity.outcome.error.agentDisconnectedUnknown'],
    ['failure', 'activity.outcome.error.agentDisconnected'],
  ])('renders a %s agent disconnect as %s', (result, expected) => {
    expect(phrase({ kind: 'error', error: { code: 'agent_disconnected' } }, result)).toBe(expected)
  })

  // The digest is dropped on write when it is not well-formed, so a refresh that happened can
  // arrive with nothing to name. "updated to —" would describe a digest of "—".
  it('says a refresh happened even when its digest could not be stored', () => {
    expect(phrase({ kind: 'digest', digest: { change: 'refreshed' } })).toBe(
      'activity.outcome.digest.refreshedUnnamed',
    )
  })

  it('names why a session ended, where that is more than the client going away', () => {
    expect(
      phrase({
        kind: 'terminal',
        terminal: { event: 'end', durationMs: 60_000, endReason: 'idle_timeout' },
      }),
    ).toBe(
      'activity.outcome.terminal.endedAfter(duration=1m) · activity.outcome.terminal.endReason.idleTimeout',
    )
  })

  // The controller allowlists error codes, but a newer one still has to render as something.
  it('names an error code it has no sentence for', () => {
    expect(phrase({ kind: 'error', error: { code: 'brand_new_code' } })).toBe(
      'activity.outcome.error.code(code=brand_new_code)',
    )
  })

  it.each([
    ['no outcome at all', undefined],
    ['a kind this build does not know', { kind: 'teleported' }],
    ['a kind whose arm is missing', { kind: 'lifecycle' }],
  ])('renders nothing for %s, so the row can fall back', (_label, outcome) => {
    expect(phrase(outcome)).toBe('')
  })
})

describe('reasonLabel', () => {
  // The backend's slug vocabulary grows on its own schedule — the Compose preflight alone defines
  // 23 refusals — so an unknown slug is named through one generic line rather than disappearing.
  it('falls back to a generic line that names the slug', () => {
    expect(reasonLabel(keys, 'config-hash-drift')).toBe(
      'activity.outcome.reasonSlug(reason=config-hash-drift)',
    )
  })

  it('renders the slugs an operator meets most often', () => {
    expect(reasonLabel(keys, 'agent-offline')).toBe('activity.outcome.reason.agentOffline')
  })
})

describe('auditDetailText', () => {
  function event(overrides: Partial<AuditEvent> = {}): AuditEvent {
    return {
      operationId: 'op-1',
      trigger: 'manual',
      actor: 'roberto',
      targetType: 'container',
      targetId: 'ctr-1',
      action: 'container.remove',
      result: 'success',
      startedAt: '2026-07-04T04:00:00Z',
      ...overrides,
    } as AuditEvent
  }

  it('prefers the outcome phrase', () => {
    const text = auditDetailText(
      keys,
      event({
        errorDetails: 'ignored while there is a phrase',
        outcome: { kind: 'lifecycle', lifecycle: { op: 'stop', objectKind: 'container' } } as AuditEvent['outcome'],
      }),
    )

    expect(text).toBe('activity.outcome.lifecycle.stopped(object=activity.outcome.object.container)')
  })

  it('falls back to the error the action reported', () => {
    expect(auditDetailText(keys, event({ result: 'failure', errorDetails: 'no such container' })))
      .toBe('no such container')
  })

  it('falls back to what the row is about at all', () => {
    expect(auditDetailText(appT, event())).toBe('container · manual')
    inLocale('it', () => expect(auditDetailText(appT, event({ targetType: 'node' }))).toBe('nodo · manuale'))
    // Kinds a newer controller may send are shown as it names them.
    expect(auditDetailText(appT, event({ targetType: 'stack', trigger: 'webhook' } as never))).toBe('stack · webhook')
  })
})
