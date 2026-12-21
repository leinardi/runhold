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

import type { AuditEvent, AuditOutcome } from '@/api/audit'
import { formatDigest } from '@/lib/digest'
import { spacedDuration } from '@/lib/duration'
import { formatBytes } from '@/lib/pruneFormat'
import type { Translate } from '@/lib/translate'

/**
 * auditOutcomePhrase renders an audit event's structured outcome as the sentence its Activity row
 * shows.
 *
 * The outcome is stored as enums, counts, bytes and digests rather than as a sentence, so the
 * sentence is assembled here. That is not a style choice: @intlify/vue-i18n/no-dynamic-keys is an
 * error in this project, so every key has to be spelled out literally — which is also what keeps
 * the column translatable, and what keeps free text out of a column nothing downstream redacts.
 */
export function auditOutcomePhrase(
  t: Translate,
  outcome: AuditOutcome | undefined | null,
  result?: string,
): string {
  if (!outcome) return ''

  // A kind this build does not know, or an arm missing beside the kind that names it, renders
  // nothing: the row then falls back down its own chain rather than showing half a sentence.
  return ARM_PHRASE[outcome.kind]?.(t, outcome, result) ?? ''
}

/**
 * auditDetailText is what the Detail column shows for one event, in three rungs, best first.
 *
 * The outcome is the phrase the row is for; a row written before outcomes existed, or one whose
 * action is its own whole phrase, falls back to the error the action reported -- safe to show
 * because error_details is redacted on the way in -- and then to what the row is about at all.
 *
 * Shared by the column and by the Activity search on purpose. An operator searches for what they
 * can see, so a search that read one chain while the column rendered another would silently fail
 * on exactly the rows an incident is about.
 */
export function auditDetailText(t: Translate, event: AuditEvent): string {
  const phrase = auditOutcomePhrase(t, event.outcome, event.result)
  if (phrase) return phrase

  if (event.errorDetails) return event.errorDetails

  return [aboutTarget(t, event.targetType), aboutTrigger(t, event.trigger)].filter(Boolean).join(' · ')
}

const KNOWN_TARGETS: ReadonlySet<string> = new Set([
  'service', 'compose_service', 'container', 'node', 'agent', 'agent_token', 'job', 'network', 'volume', 'config', 'secret',
])
const KNOWN_TRIGGERS: ReadonlySet<string> = new Set(['manual', 'schedule', 'api_token'])

// A kind this build does not know is shown as the controller names it, rather than dropped.
function aboutTarget(t: Translate, kind: string): string {
  // eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys
  return KNOWN_TARGETS.has(kind) ? t(`activity.about.target.${kind}`) : kind
}

function aboutTrigger(t: Translate, trigger: string): string {
  // eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys
  return KNOWN_TRIGGERS.has(trigger) ? t(`activity.about.trigger.${trigger}`) : trigger
}

// One builder per arm. A lookup rather than a switch because the kinds are data -- the union grows
// on the backend -- and these are object keys, not i18n keys, so nothing here is interpolated into
// a translation lookup.
const ARM_PHRASE: Record<
  string,
  (t: Translate, outcome: AuditOutcome, result?: string) => string
> = {
  lifecycle: (t, outcome) => (outcome.lifecycle ? lifecyclePhrase(t, outcome.lifecycle) : ''),
  digest: (t, outcome) => (outcome.digest ? digestPhrase(t, outcome.digest) : ''),
  prune: (t, outcome) => (outcome.prune ? prunePhrase(t, outcome.prune) : ''),
  run: (t, outcome) => (outcome.run ? runPhrase(t, outcome.run) : ''),
  reason: (t, outcome) => (outcome.reason ? reasonPhrase(t, outcome.reason) : ''),
  terminal: (t, outcome) => (outcome.terminal ? terminalPhrase(t, outcome.terminal) : ''),
  error: (t, outcome, result) => (outcome.error ? errorPhrase(t, outcome.error, result) : ''),
}

/** phaseLabel supplies the prefix of a reason sentence: where the decision was reached. */
function phaseLabel(t: Translate, phase: string): string {
  switch (phase) {
    case 'preflight':
      return t('activity.outcome.phase.preflight')
    case 'policy':
      return t('activity.outcome.phase.policy')
    case 'blocked':
      return t('activity.outcome.phase.blocked')
    case 'cleared':
      return t('activity.outcome.phase.cleared')
    default:
      return ''
  }
}

/**
 * reasonLabel renders a reason slug.
 *
 * One key is parameterized rather than enumerated: the Compose preflight alone defines 23
 * refusals, and the image-check states and the controller's own decisions add more; the set grows
 * on the backend and spelling one key per slug would rot on the next addition. Dynamic *values*
 * are fine — only dynamic keys are banned — so a slug with no key of its own is named through a
 * single generic line. The slugs an operator meets most often get a sentence of their own.
 */
// One branch per key, because @intlify/vue-i18n/no-dynamic-keys is an error here: a lookup
// table of keys would be shorter and would not compile past the linter.
// fallow-ignore-next-line complexity
export function reasonLabel(t: Translate, reason: string): string {
  switch (reason) {
    case 'agent-offline':
      return t('activity.outcome.reason.agentOffline')
    case 'quarantined':
      return t('activity.outcome.reason.quarantined')
    case 'policy-blocked':
      return t('activity.outcome.reason.policyBlocked')
    case 'target-busy':
      return t('activity.outcome.reason.targetBusy')
    case 'protect-labels-overridden':
      return t('activity.outcome.reason.protectOverridden')
    case 'job-locked':
      return t('activity.outcome.reason.jobLocked')
    case 'current':
      return t('activity.outcome.reason.current')
    case 'pinned':
      return t('activity.outcome.reason.pinned')
    case 'semver-pinned':
      return t('activity.outcome.reason.semverPinned')
    case 'monitor':
      return t('activity.outcome.reason.monitor')
    case 'auth-failed':
      return t('activity.outcome.reason.authFailed')
    case 'forbidden':
      return t('activity.outcome.reason.forbidden')
    case 'no-credential':
      return t('activity.outcome.reason.noCredential')
    case 'instances-not-all-running':
    case 'instance-stopped':
      return t('activity.outcome.reason.instanceStopped')
    case 'instances-run-different-images':
      return t('activity.outcome.reason.mixedImages')
    case 'no-image-check':
      return t('activity.outcome.reason.noImageCheck')
    case 'running-digest-unknown':
      return t('activity.outcome.reason.runningDigestUnknown')
    case 'local-image':
      return t('activity.outcome.reason.localImage')
    case 'dry-run':
      return t('activity.outcome.reason.dryRun')
    case 'protected':
      return t('activity.outcome.reason.protected')
    case 'no-single-platform':
      return t('activity.outcome.reason.noSinglePlatform')
    case 'agent-capability-ineligible':
      return t('activity.outcome.reason.agentIneligible')
    case 'registry-auth-failed':
      return t('activity.outcome.reason.registryAuthFailed')
    case 'no-registry-credential':
      return t('activity.outcome.reason.noRegistryCredential')
    default:
      return t('activity.outcome.reasonSlug', { reason })
  }
}

/** objectLabel names what a lifecycle operation acted on. */
function objectLabel(t: Translate, kind: string): string {
  switch (kind) {
    case 'service':
      return t('activity.outcome.object.service')
    case 'compose_service':
      return t('activity.outcome.object.composeService')
    case 'container':
      return t('activity.outcome.object.container')
    case 'node':
      return t('activity.outcome.object.node')
    case 'network':
      return t('activity.outcome.object.network')
    case 'volume':
      return t('activity.outcome.object.volume')
    case 'config':
      return t('activity.outcome.object.config')
    case 'secret':
      return t('activity.outcome.object.secret')
    default:
      return t('activity.outcome.object.resource')
  }
}

/** priorStateLabel names the state an object was in, and is empty where saying so adds nothing. */
function priorStateLabel(t: Translate, state: string | undefined): string {
  switch (state) {
    case 'created':
      return t('activity.outcome.priorState.created')
    case 'running':
      return t('activity.outcome.priorState.running')
    case 'paused':
      return t('activity.outcome.priorState.paused')
    case 'restarting':
      return t('activity.outcome.priorState.restarting')
    case 'removing':
      return t('activity.outcome.priorState.removing')
    case 'exited':
    case 'stopped':
      return t('activity.outcome.priorState.stopped')
    case 'dead':
      return t('activity.outcome.priorState.dead')
    default:
      return ''
  }
}

function lifecyclePhrase(t: Translate, arm: NonNullable<AuditOutcome['lifecycle']>): string {
  switch (arm.op) {
    case 'restart':
      return arm.mode === 'rolling'
        ? t('activity.outcome.lifecycle.rollingRestart')
        : t('activity.outcome.lifecycle.restarted', { object: objectLabel(t, arm.objectKind) })
    case 'stop':
      return t('activity.outcome.lifecycle.stopped', { object: statefulObject(t, arm) })
    case 'remove':
      return t('activity.outcome.lifecycle.removed', { object: statefulObject(t, arm) })
    default:
      return ''
  }
}

// A removal reads differently depending on what was removed: "removed stopped container" says
// something "removed container" does not. The prior state is prefixed only where it is known and
// worth saying — "removed unknown container" would be noise. One message, so a locale can put the
// state after the noun.
function statefulObject(t: Translate, arm: NonNullable<AuditOutcome['lifecycle']>): string {
  const object = objectLabel(t, arm.objectKind)
  const state = priorStateLabel(t, arm.priorState)

  return state ? t('activity.outcome.lifecycle.statefulObject', { state, object }) : object
}

function digestPhrase(t: Translate, arm: NonNullable<AuditOutcome['digest']>): string {
  const instances = arm.instances
    ? t('activity.outcome.digest.instances', {
        refreshed: arm.instances.refreshed,
        total: arm.instances.total,
      })
    : ''

  return join([digestHead(t, arm), instances])
}

function digestHead(t: Translate, arm: NonNullable<AuditOutcome['digest']>): string {
  switch (arm.change) {
    case 'refreshed':
      // The digest is dropped on write when it is not well-formed, so a refresh that happened can
      // arrive with nothing to name. Saying "updated to —" would describe a digest of "—".
      if (!arm.to) return t('activity.outcome.digest.refreshedUnnamed')

      return arm.from
        ? t('activity.outcome.digest.refreshedFromTo', {
            from: formatDigest(arm.from),
            to: formatDigest(arm.to),
          })
        : t('activity.outcome.digest.refreshed', { to: formatDigest(arm.to) })
    case 'unchanged':
      return t('activity.outcome.digest.unchanged')
    case 'mixed':
      return t('activity.outcome.digest.mixed')
    default:
      return t('activity.outcome.digest.unknown')
  }
}

function prunePhrase(t: Translate, arm: NonNullable<AuditOutcome['prune']>): string {
  if (arm.removed === 0 && arm.reclaimedBytes === 0) {
    return arm.dryRun
      ? t('activity.outcome.prune.nothingToPrune')
      : t('activity.outcome.prune.nothingRemoved')
  }

  // A dry run removed nothing: it says what a prune would do, in both halves of the phrase.
  const bytes = formatBytes(arm.reclaimedBytes)
  const head = arm.dryRun
    ? join([t('activity.outcome.prune.wouldReclaim', { bytes }), t('activity.outcome.prune.wouldRemove', { count: arm.removed })])
    : join([t('activity.outcome.prune.reclaimed', { bytes }), t('activity.outcome.prune.removed', { count: arm.removed }, arm.removed)])
  const protectedSkipped = arm.protectedSkipped
    ? t('activity.outcome.prune.protectedSkipped', { count: arm.protectedSkipped }, arm.protectedSkipped)
    : ''

  return join([head, protectedSkipped])
}

function runPhrase(t: Translate, arm: NonNullable<AuditOutcome['run']>): string {
  const counts = { scanned: arm.scanned, updated: arm.updated, skipped: arm.skipped, failed: arm.failed }

  // A dry run updated nothing; its "updated" count is what a real run would have updated.
  return arm.dryRun
    ? join([t('activity.outcome.run.dryRun'), t('activity.outcome.run.countsDryRun', counts)])
    : t('activity.outcome.run.counts', counts)
}

function reasonPhrase(t: Translate, arm: NonNullable<AuditOutcome['reason']>): string {
  const prefix = phaseLabel(t, arm.phase)
  const reason = reasonLabel(t, arm.reason)
  const sentence = prefix ? `${prefix} ${reason}` : reason

  return arm.registryHost
    ? join([sentence, t('activity.outcome.reason.registryHost', { host: arm.registryHost })])
    : sentence
}

function terminalPhrase(t: Translate, arm: NonNullable<AuditOutcome['terminal']>): string {
  switch (arm.event) {
    case 'start':
      return startedPhrase(t, arm)
    case 'attach':
      return arm.takeover
        ? t('activity.outcome.terminal.attachedTakeover')
        : t('activity.outcome.terminal.attached')
    case 'detach':
      return t('activity.outcome.terminal.detached')
    case 'end_requested':
      return t('activity.outcome.terminal.endRequested')
    case 'end':
      return join([endedPhrase(t, arm), exitPhrase(t, arm.exitCode), endReasonLabel(t, arm.endReason)])
    default:
      return ''
  }
}

// Accepted, never "opened": the row is written before anything is dispatched, so an agent that
// refuses the start would still have produced it.
function startedPhrase(t: Translate, arm: NonNullable<AuditOutcome['terminal']>): string {
  const accepted = arm.node
    ? t('activity.outcome.terminal.acceptedOn', { node: arm.node })
    : t('activity.outcome.terminal.accepted')

  return arm.custom ? join([accepted, t('activity.outcome.terminal.custom')]) : accepted
}

// endReasonLabel names why a session ended, for the reasons that are not simply "the person
// closed it". A slug with no sentence of its own is named through the same generic line the
// refusal reasons use.
// One branch per key, because @intlify/vue-i18n/no-dynamic-keys is an error here: a lookup
// table of keys would be shorter and would not compile past the linter.
// fallow-ignore-next-line complexity
function endReasonLabel(t: Translate, endReason: string | undefined): string {
  switch (endReason) {
    case undefined:
    case '':
    case 'client_disconnected':
      return ''
    case 'ended_by_operator':
      return t('activity.outcome.terminal.endReason.endedByOperator')
    case 'idle_timeout':
      return t('activity.outcome.terminal.endReason.idleTimeout')
    case 'lifetime_exceeded':
      return t('activity.outcome.terminal.endReason.lifetimeExceeded')
    case 'agent_disconnected':
      return t('activity.outcome.terminal.endReason.agentDisconnected')
    case 'superseded':
      return t('activity.outcome.terminal.endReason.superseded')
    case 'controller_shutdown':
      return t('activity.outcome.terminal.endReason.controllerShutdown')
    default:
      return t('activity.outcome.terminal.endReason.other', { reason: endReason })
  }
}

function endedPhrase(t: Translate, arm: NonNullable<AuditOutcome['terminal']>): string {
  return arm.durationMs
    ? t('activity.outcome.terminal.endedAfter', { duration: spacedDuration(arm.durationMs) })
    : t('activity.outcome.terminal.ended')
}

function exitPhrase(t: Translate, exitCode: number | undefined): string {
  if (exitCode === undefined) return ''

  // -1 is the agent's own "the process never ran", and reporting it as exit status -1 would
  // describe a status nothing produced.
  return exitCode < 0
    ? t('activity.outcome.terminal.noExit')
    : t('activity.outcome.terminal.exit', { code: exitCode })
}

function errorPhrase(
  t: Translate,
  arm: NonNullable<AuditOutcome['error']>,
  result?: string,
): string {
  const status = arm.status ? t('activity.outcome.error.status', { status: arm.status }) : ''
  const reason = arm.reason ? reasonLabel(t, arm.reason) : ''

  return join([status, errorHead(t, arm.code, result), reason])
}

// unresolved is the difference between "the agent stopped answering, so nobody knows whether the
// mutation took effect" and "the agent answered, and the answer was a timeout of its own". Both
// carry the code `timeout`; only the first is an open question, and only the row's result can tell
// them apart.
function unresolved(result?: string): boolean {
  return result === 'indeterminate'
}

// One branch per key, because @intlify/vue-i18n/no-dynamic-keys is an error here: a lookup
// table of keys would be shorter and would not compile past the linter.
// fallow-ignore-next-line complexity
function errorHead(t: Translate, code: string, result?: string): string {
  switch (code) {
    case 'timeout':
      return unresolved(result)
        ? t('activity.outcome.error.timeoutUnknown')
        : t('activity.outcome.error.timeout')
    case 'canceled':
      return unresolved(result)
        ? t('activity.outcome.error.canceledUnknown')
        : t('activity.outcome.error.canceled')
    case 'agent_disconnected':
      return unresolved(result)
        ? t('activity.outcome.error.agentDisconnectedUnknown')
        : t('activity.outcome.error.agentDisconnected')
    case 'send_failed':
      return t('activity.outcome.error.sendFailed')
    case 'orphaned':
      return t('activity.outcome.error.orphaned')
    case 'run_failed':
      return t('activity.outcome.error.runFailed')
    case 'unrecognized_status':
      return t('activity.outcome.error.unrecognizedStatus')
    case 'malformed_payload':
      return t('activity.outcome.error.malformedPayload')
    default:
      return t('activity.outcome.error.code', { code })
  }
}

// join is the separator the console uses between the parts of one detail cell, dropping the parts
// that had nothing to say.
function join(parts: string[]): string {
  return parts.filter(Boolean).join(' · ')
}
