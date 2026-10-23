<!--
  - This file is part of Runhold.
  -
  - Copyright (c) 2026 Roberto Leinardi
  -
  - Runhold is free software: you can redistribute it and/or modify
  - it under the terms of the GNU General Public License as published by
  - the Free Software Foundation, either version 3 of the License, or
  - (at your option) any later version.
  -
  - Runhold is distributed in the hope that it will be useful,
  - but WITHOUT ANY WARRANTY; without even the implied warranty of
  - MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
  - GNU General Public License for more details.
  -
  - You should have received a copy of the GNU General Public License
  - along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
  -->

<!--
  - The instances a workload is actually made of, and the actions that act on them.
  -
  - Actions are instance-scoped by default. "All instances" is a separate, confirmed action rather
  - than a default, because the two have different blast radii and an operator who meant one must
  - never get the other. Both go through the same preflight: a single misclick must not be able to
  - destroy a running container, whatever its scope.
  -
  - The multi-instance run is orchestrated here, in the browser: closing the tab halts it where it
  - stands, and the confirmation says so rather than implying Runhold will finish the job on its own.
  -->
<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useQuery, useQueryClient } from '@tanstack/vue-query'
import { RotateCcw, ScrollText, Square, SquareTerminal, Trash2 } from '@lucide/vue'
import { containerKeys, type Container } from '@/api/containers'
import { agentKeys, listAgents } from '@/api/agents'
import { auditKeys } from '@/api/audit'
import { deleteContainer, restartContainer, stopContainer } from '@/api/mutations'
import { errorMessage } from '@/api/client'
import { containerStatus } from '@/lib/containerStatus'
import { formatDigest } from '@/lib/digest'
import {
  blockingReasons,
  type InstanceOutcome,
  type InstanceTarget,
  type RunAggregate,
} from '@/lib/instanceRun'
import { useInstanceRun } from '@/composables/useInstanceRun'
import { useSession } from '@/composables/useSession'
import { useToast } from '@/composables/useToast'
import { isAgentUnreachable } from '@/composables/useAgentReachability'
import Section from './Section.vue'
import NodeChip from '../NodeChip.vue'
import StatusBadge from '../StatusBadge.vue'
import InstanceActionDialog, { type InstanceAction, type InstanceRequest } from './InstanceActionDialog.vue'
import { formatUptime } from '@/composables/useTimeFormat'

const props = defineProps<{
  workloadName: string
  /** Compose instances are declared elsewhere, which changes what removing one means. */
  isCompose: boolean
  instances: Container[]
  pending: boolean
  /**
   * The page's reachability verdict, which covers more than an offline agent: a failed tasks/nodes
   * read leaves reachability unknown, and acting on an unknown is not safer than acting on a
   * known-bad.
   */
  blocked: boolean
  blockedReason?: string | undefined
  /** Re-reads the instance list once a run finishes, so membership drift can be reported. */
  refresh: () => Promise<Container[]>
  /**
   * The action bar's Restart, Stop or Remove on a sole-instance workload: the same row action, so
   * the bar and the row share one confirmation, one protect-label override and one audit path.
   */
  request?: { action: InstanceAction; seq: number } | null
}>()

const emit = defineEmits<{
  'open-instance': [containerId: string]
  'open-runtime': [payload: { containerId: string; name: string; tab: 'logs' | 'terminal' }]
}>()

const { t } = useI18n()
const { isAdmin } = useSession()
const toast = useToast()
const queryClient = useQueryClient()
const run = useInstanceRun()

const pendingAction = ref<InstanceRequest | null>(null)

const PROTECT_LABEL = 'runhold.prune.protect'

// Agent status, not just the container's agent-offline flag: the server raises that flag only for
// an agent that is offline, while a degraded one is connected and cannot reach Docker. Every
// dispatch to it fails, so an "all instances" run against one is a run guaranteed to fail on every
// target — exactly what the up-front eligibility rule exists to prevent.
const { data: agentsData } = useQuery({
  queryKey: agentKeys.list(),
  queryFn: ({ signal }) => listAgents(signal),
})

const agentStatus = computed(
  () => new Map<string, string | null | undefined>((agentsData.value ?? []).map((agent) => [agent.agentId, agent.status])),
)

function instanceName(instance: Container): string {
  return instance.name.replace(/^\//, '')
}

function isUnreachable(instance: Container): boolean {
  return !!instance.flags?.includes('agent-offline') || isAgentUnreachable(agentStatus.value.get(instance.agentId))
}

function isProtected(instance: Container): boolean {
  return instance.labels?.[PROTECT_LABEL] === 'true'
}

function unreachableReason(instance: Container): string | undefined {
  if (isUnreachable(instance)) return t('workloads.detail.actionReason.agentOffline')
  // The page's own verdict, which also covers "reachability unknown" — a failed join is not
  // evidence that acting is safe.
  if (props.blocked) return props.blockedReason ?? t('workloads.detail.actionReason.agentOffline')

  return undefined
}

/**
 * Why this instance cannot take this action, or undefined when it can.
 *
 * Every reason here is knowable before anything is dispatched, which is what lets an "all
 * instances" run refuse up front instead of failing halfway through.
 */
function ineligibleReason(
  instance: Container,
  action: InstanceAction,
  // A protect label is a hard block for the whole-workload run — the plan's rule is that any
  // ineligible member refuses it up front — but for one instance an admin can override it, exactly
  // as Container Detail does for the same container and the same endpoint.
  overridable = false,
): string | undefined {
  // Reachability before role, matching the action bar: on a sole-instance workload the bar button
  // and this row target the same container, and the two must not explain one block two ways. An
  // unreachable agent makes the action impossible for anyone, so "Admin role required" would tell
  // a viewer to go and find someone who could not do it either.
  const unreachable = unreachableReason(instance)
  if (unreachable) return unreachable

  if (!isAdmin.value) return t('workloads.detail.actionReason.adminOnlyAction')

  if (action === 'remove' && isProtected(instance) && !overridable) {
    return t('workloads.instances.reason.protected', { label: PROTECT_LABEL })
  }

  if (action === 'stop' && instance.status !== 'running') {
    return t('workloads.instances.reason.notRunning')
  }

  return undefined
}

function terminalReason(instance: Container): string | undefined {
  // Reachability before role, for the same reason as ineligibleReason above.
  const unreachable = unreachableReason(instance)
  if (unreachable) return unreachable

  if (!isAdmin.value) return t('workloads.detail.actionReason.adminOnlyAction')

  if (instance.status !== 'running') return t('workloads.instances.reason.notRunning')

  return undefined
}

function targetFor(instance: Container, action: InstanceAction): InstanceTarget {
  return {
    id: instance.containerId,
    name: instanceName(instance),
    ineligibleReason: ineligibleReason(instance, action, isAdmin.value),
  }
}

// A row's own gate: the same reasons, except that an admin may override a protect label for a
// single instance — the dialog then offers the audited opt-in.
function rowReason(instance: Container, action: InstanceAction): string | undefined {
  return ineligibleReason(instance, action, isAdmin.value)
}

// The order the operator sees is the order the run uses.
function targetsFor(action: InstanceAction): InstanceTarget[] {
  return props.instances.map((instance) => ({
    id: instance.containerId,
    name: instanceName(instance),
    ineligibleReason: ineligibleReason(instance, action),
  }))
}

// Any ineligible member blocks the run: starting one that is guaranteed to skip or fail partway
// leaves the operator working out which half of the workload was touched.
const pendingBlockers = computed(() =>
  pendingAction.value ? blockingReasons(pendingAction.value.targets) : [],
)

const dialogBlockedReason = computed(() =>
  pendingBlockers.value.length
    ? pendingBlockers.value.join('; ')
    : null,
)

// Written out per case rather than looked up by key: a dynamic message key cannot be checked
// against the catalog, so a missing translation would surface as a raw key at runtime.
function actionLabel(action: InstanceAction, scope: 'one' | 'all'): string {
  if (scope === 'one') {
    if (action === 'restart') return t('workloads.instances.action.restartOne')
    if (action === 'stop') return t('workloads.instances.action.stopOne')

    return t('workloads.instances.action.removeOne')
  }

  if (action === 'restart') return t('workloads.instances.action.restart')
  if (action === 'stop') return t('workloads.instances.action.stop')

  return t('workloads.instances.action.remove')
}

function execute(action: InstanceAction, containerId: string, override = false): Promise<unknown> {
  if (action === 'restart') return restartContainer(containerId)
  if (action === 'stop') return stopContainer(containerId)

  return deleteContainer(containerId, override)
}

// The one protected instance a single-target remove is aimed at, when there is one. The whole-run
// path never reaches this: a protected member blocks that before it starts.
const pendingProtected = computed(() => {
  const request = pendingAction.value
  if (!request || request.scope !== 'one' || request.action !== 'remove') return false

  return props.instances.some(
    (instance) => instance.containerId === request.targets[0]?.id && isProtected(instance),
  )
})

function askAll(action: InstanceAction) {
  pendingAction.value = {
    action,
    scope: 'all',
    subject: props.workloadName,
    targets: targetsFor(action),
  }
}

function askOne(instance: Container, action: InstanceAction) {
  pendingAction.value = {
    action,
    scope: 'one',
    subject: instanceName(instance),
    targets: [targetFor(instance, action)],
  }
}

watch(() => props.request?.seq, () => {
  if (props.request && props.instances.length === 1) askOne(props.instances[0]!, props.request.action)
}, { immediate: true }) // a deep link can ask before this section has mounted

// The outcome of an action is not visible in the row until inventory catches up, so it is reported
// here too. A failure that reaches nobody is the same as a failure nobody can act on.
function reportRun(aggregate: RunAggregate, subject: string) {
  if (aggregate === 'all-succeeded') {
    toast.success(t('toast.instances.succeeded', { name: subject }), {
      actionLabel: t('common.action.viewInActivity'),
      actionTo: '/activity',
    })

    return
  }

  toast.error(t('toast.instances.failed', { name: subject }))
}

async function confirmRun(optIn = false) {
  const request = pendingAction.value
  if (!request) return

  // The override is audited server-side (prune.protect_override); it only applies where the dialog
  // offered the switch, which is a single protected instance an admin is removing.
  const override = optIn && pendingProtected.value

  pendingAction.value = null

  try {
    const report = await run.start({
      action: actionLabel(request.action, request.scope),
      targets: request.targets,
      // A removal is expected to make its targets disappear, so their absence afterwards is the
      // action working rather than the workload changing under the run.
      expectRemoval: request.action === 'remove',
      execute: (target) => execute(request.action, target.id, override),
      currentTargets: async () => {
        const current = await props.refresh()

        return current.map((instance) => ({
          id: instance.containerId,
          name: instanceName(instance),
        }))
      },
    })

    reportRun(report.aggregate, request.subject)
  } catch (err) {
    // A rejection here is the orchestration itself failing — the post-run re-read, say — not a
    // target refusing, which is recorded per instance instead.
    toast.error(errorMessage(err, t('toast.instances.failed', { name: request.subject })))
  } finally {
    void queryClient.invalidateQueries({ queryKey: containerKeys.all })
    void queryClient.invalidateQueries({ queryKey: auditKeys.all })
  }
}

function outcomeLabel(outcome: InstanceOutcome): string {
  switch (outcome) {
    case 'succeeded':
      return t('workloads.instances.outcome.succeeded')
    case 'failed':
      return t('workloads.instances.outcome.failed')
    case 'vanished':
      return t('workloads.instances.outcome.vanished')
    case 'skipped':
      return t('workloads.instances.outcome.skipped')
    case 'pending':
      return t('workloads.instances.outcome.pending')
    default:
      return t('workloads.instances.outcome.aborted')
  }
}

function aggregateLabel(aggregate: RunAggregate): string {
  switch (aggregate) {
    case 'all-succeeded':
      return t('workloads.instances.aggregate.allSucceeded')
    case 'partial':
      return t('workloads.instances.aggregate.partial')
    case 'all-failed':
      return t('workloads.instances.aggregate.allFailed')
    default:
      return t('workloads.instances.aggregate.aborted')
  }
}

function instanceHealth(instance: Container): string {
  if (instance.healthStatus) return instance.healthStatus
  if (instance.restartCount > 0) {
    return t('workloads.detail.instances.restarts', { count: instance.restartCount })
  }

  return '—'
}

// One run at a time. A single dispatch interleaved with a sequential run would act outside the
// order the operator confirmed, and land in neither run's report.
const busy = computed(() => run.running.value)
</script>

<template>
  <Section
    :title="t('workloads.detail.sections.instances')"
    :count="instances.length"
    :pad="false"
  >
    <div class="allbar">
      <span class="allbar__label">{{ t('workloads.instances.allInstances') }}</span>
      <button
        v-for="action in (['restart', 'stop', 'remove'] as InstanceAction[])"
        :key="action"
        type="button"
        :class="['allbtn', { 'allbtn--danger': action === 'remove' }]"
        :disabled="!isAdmin || !instances.length || busy"
        :title="isAdmin ? undefined : t('workloads.detail.actionReason.adminOnlyAction')"
        @click="askAll(action)"
      >
        {{ actionLabel(action, 'all') }}
      </button>
    </div>

    <div class="tbl-wrap">
      <table class="tbl flip instances-tbl">
        <thead>
          <tr>
            <th>{{ t('workloads.detail.tableHeaders.instance') }}</th>
            <th>{{ t('workloads.detail.tableHeaders.node') }}</th>
            <th>{{ t('workloads.detail.tableHeaders.state') }}</th>
            <th>{{ t('workloads.detail.tableHeaders.health') }}</th>
            <th class="num">
              {{ t('workloads.detail.tableHeaders.age') }}
            </th>
            <th>{{ t('workloads.detail.tableHeaders.digest') }}</th>
            <th class="acts-h col-actions">
              {{ t('workloads.instances.actionsHeader') }}
            </th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="instance in instances"
            :key="instance.containerId"
            :class="{ 'row-stale': isUnreachable(instance) }"
          >
            <th
              scope="row"
              class="rowhead mono"
            >
              <button
                type="button"
                class="rowlink"
                @click="emit('open-instance', instance.containerId)"
              >
                {{ instanceName(instance) }}
              </button>
            </th>
            <td :data-label="t('workloads.detail.tableHeaders.node')">
              <NodeChip
                v-if="instance.nodeId"
                :node-id="instance.nodeId"
              />
              <span
                v-else
                class="faint"
              >—</span>
            </td>
            <td :data-label="t('workloads.detail.tableHeaders.state')">
              <StatusBadge :status="containerStatus(instance)" />
              <span
                v-if="isUnreachable(instance)"
                class="stale-tag"
              >{{ t('workloads.instances.staleTag') }}</span>
            </td>
            <td :data-label="t('workloads.detail.tableHeaders.health')">
              {{ instanceHealth(instance) }}
            </td>
            <td
              class="num"
              :data-label="t('workloads.detail.tableHeaders.age')"
            >
              {{ formatUptime(instance.startedAt) }}
            </td>
            <td
              class="mono dig"
              :data-label="t('workloads.detail.tableHeaders.digest')"
            >
              {{ formatDigest(instance.imageDigest) }}
            </td>
            <!-- col-actions is what makes this an action cell rather than a value cell: it pins the
                 column on a wide table and, in the flipped card, groups the buttons to the right
                 instead of spreading them under a printed "ACTIONS" label. -->
            <td
              class="acts col-actions"
              :data-label="t('workloads.instances.actionsHeader')"
            >
              <button
                type="button"
                class="iact"
                :disabled="!!unreachableReason(instance)"
                :title="unreachableReason(instance) ?? t('workloads.detail.action.logs')"
                :aria-label="t('workloads.detail.action.logs')"
                @click="emit('open-runtime', { containerId: instance.containerId, name: instanceName(instance), tab: 'logs' })"
              >
                <ScrollText :size="14" />
              </button>
              <button
                type="button"
                class="iact"
                :disabled="!!terminalReason(instance)"
                :title="terminalReason(instance) ?? t('workloads.detail.action.terminal')"
                :aria-label="t('workloads.detail.action.terminal')"
                @click="emit('open-runtime', { containerId: instance.containerId, name: instanceName(instance), tab: 'terminal' })"
              >
                <SquareTerminal :size="14" />
              </button>
              <button
                type="button"
                class="iact"
                :disabled="!!rowReason(instance, 'restart') || busy"
                :title="rowReason(instance, 'restart') ?? t('workloads.instances.action.restartOne')"
                :aria-label="t('workloads.instances.action.restartOne')"
                @click="askOne(instance, 'restart')"
              >
                <RotateCcw :size="14" />
              </button>
              <button
                type="button"
                class="iact"
                :disabled="!!rowReason(instance, 'stop') || busy"
                :title="rowReason(instance, 'stop') ?? t('workloads.instances.action.stopOne')"
                :aria-label="t('workloads.instances.action.stopOne')"
                @click="askOne(instance, 'stop')"
              >
                <Square :size="14" />
              </button>
              <button
                type="button"
                class="iact iact--danger"
                :disabled="!!rowReason(instance, 'remove') || busy"
                :title="rowReason(instance, 'remove') ?? t('workloads.instances.action.removeOne')"
                :aria-label="t('workloads.instances.action.removeOne')"
                @click="askOne(instance, 'remove')"
              >
                <Trash2 :size="14" />
              </button>
            </td>
          </tr>
          <tr v-if="!instances.length && !pending">
            <td
              colspan="7"
              class="empty-cell"
            >
              {{ t('workloads.detail.noInstances') }}
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- The run's own account of itself: which instances it touched, and what happened to each. -->
    <div
      v-if="run.results.value.length"
      class="runreport"
    >
      <div class="runreport__head">
        <span class="runreport__action">{{ run.action.value }}</span>
        <span
          v-if="run.report.value"
          class="runreport__agg"
          :class="run.report.value.aggregate"
        >{{ aggregateLabel(run.report.value.aggregate) }}</span>
        <span
          v-else
          class="runreport__agg"
        >{{ t('workloads.instances.running') }}</span>
      </div>

      <p
        v-if="run.report.value?.abortReason"
        class="runreport__abort"
      >
        {{ t('workloads.instances.abortedBy', { reason: run.report.value.abortReason }) }}
      </p>

      <table class="tbl runreport__tbl">
        <tbody>
          <tr
            v-for="result in run.results.value"
            :key="result.id"
          >
            <th
              scope="row"
              class="mono"
            >
              {{ result.name }}
            </th>
            <td :class="'oc-' + result.outcome">
              {{ outcomeLabel(result.outcome) }}
            </td>
            <td class="rr-detail">
              {{ result.detail ?? '' }}
            </td>
          </tr>
        </tbody>
      </table>

      <p
        v-if="run.driftUnknown.value"
        class="runreport__drift"
      >
        {{ t('workloads.instances.driftUnknown') }}
      </p>

      <p
        v-else-if="run.drift.value.added.length || run.drift.value.removed.length"
        class="runreport__drift"
      >
        {{ t('workloads.instances.drift', {
          added: run.drift.value.added.join(', ') || '—',
          removed: run.drift.value.removed.join(', ') || '—',
        }) }}
      </p>
    </div>
  </Section>

  <InstanceActionDialog
    :request="pendingAction"
    :is-compose="isCompose"
    :blocked-reason="dialogBlockedReason"
    :protected="pendingProtected"
    :can-override="isAdmin"
    :confirm-label="pendingAction ? actionLabel(pendingAction.action, pendingAction.scope) : ''"
    @confirm="confirmRun"
    @cancel="pendingAction = null"
  />
</template>

<style scoped>
.allbar {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  padding: var(--space-2-5) var(--space-3);
  border-bottom: 1px solid var(--border-subtle);
  flex-wrap: wrap;
}

.allbar__label {
  font-size: var(--text-caption);
  color: var(--fg-faint);
  text-transform: uppercase;
  letter-spacing: 0.04em;
}

.allbtn {
  height: 26px;
  padding: 0 var(--space-3);
  font-size: var(--text-caption);
  font-weight: var(--weight-semibold);
  border-radius: var(--radius-full);
  border: 1px solid var(--border-default);
  background: var(--surface-2);
  color: var(--fg-muted);
  cursor: pointer;
}

.allbtn:hover:not(:disabled) {
  color: var(--fg);
  border-color: var(--border-strong);
}

.allbtn--danger:hover:not(:disabled) {
  color: var(--danger);
  border-color: var(--danger);
}

.allbtn:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.allbtn:focus-visible,
.iact:focus-visible,
.rowlink:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: 2px;
}

.row-stale {
  opacity: 0.75;
}

.stale-tag {
  margin-left: var(--space-1-5);
  font-size: var(--text-caption);
  color: var(--fg-faint);
}

.rowlink {
  background: none;
  border: none;
  padding: 0;
  font: inherit;
  color: inherit;
  cursor: pointer;
  text-align: left;
}

.rowlink:hover {
  text-decoration: underline;
}

.acts-h,
.acts {
  text-align: right;
  white-space: nowrap;
}

/* In the flipped card these buttons are the only touch targets on the row, so they take the 44px
   minimum viewports.md asks for rather than the desktop icon padding. */
@media (max-width: 768px) {
  .instances-tbl.flip > tbody > tr > td.acts .iact {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 44px;
    height: 44px;
  }
}

.iact {
  background: none;
  border: none;
  padding: var(--space-1);
  color: var(--fg-muted);
  cursor: pointer;
  border-radius: var(--radius-sm);
}

.iact:hover:not(:disabled) {
  color: var(--fg);
  background: var(--surface-2);
}

.iact--danger:hover:not(:disabled) {
  color: var(--danger);
}

.iact:disabled {
  opacity: 0.4;
  cursor: not-allowed;
}

.mono {
  font-family: var(--font-mono);
}

.dig {
  font-size: var(--text-caption);
  color: var(--fg-muted);
}

.faint {
  color: var(--fg-faint);
}

.empty-cell {
  color: var(--fg-faint);
  text-align: center;
  padding: var(--space-5) 0;
}

.runreport {
  padding: var(--space-3);
  border-top: 1px solid var(--border-subtle);
}

.runreport__head {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  margin-bottom: var(--space-2);
}

.runreport__action {
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
  color: var(--fg);
}

.runreport__agg {
  font-size: var(--text-caption);
  color: var(--fg-muted);
}

.runreport__agg.all-succeeded {
  color: var(--ok-fg);
}

.runreport__agg.partial {
  color: var(--warn-fg);
}

.runreport__agg.all-failed,
.runreport__agg.aborted {
  color: var(--danger);
}

.runreport__abort,
.runreport__drift {
  font-size: var(--text-caption);
  color: var(--fg-faint);
  margin: 0 0 var(--space-2);
}

.runreport__tbl th,
.runreport__tbl td {
  padding: var(--space-1-5) var(--space-2);
}

.oc-succeeded { color: var(--ok-fg); }
.oc-failed { color: var(--danger); }
.oc-vanished,
.oc-skipped,
.oc-pending,
.oc-aborted { color: var(--fg-faint); }

.rr-detail {
  color: var(--fg-subtle);
}
</style>
