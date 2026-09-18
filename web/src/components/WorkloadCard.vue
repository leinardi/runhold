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

<script setup lang="ts">
import { ref, computed } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { Box, Boxes, Copy, MoreHorizontal, RefreshCw } from '@lucide/vue'
import { workloadActions, type WorkloadActionCtx, type WorkloadActionTarget } from '@/actions/actionDefs'
import {
  DropdownMenuRoot as RootDropdownMenu,
  DropdownMenuTrigger as RootDropdownMenuTrigger,
  DropdownMenuPortal,
  DropdownMenuContent as RootDropdownMenuContent,
  DropdownMenuItem as RootDropdownMenuItem,
  DropdownMenuSeparator as RootDropdownMenuSeparator,
} from 'reka-ui'
import type { Workload } from '@/api/workloads'
import { serviceKeys } from '@/api/services'
import { containerKeys } from '@/api/containers'
import { taskKeys } from '@/api/tasks'
import { auditKeys } from '@/api/audit'
import { workloadKeys } from '@/api/workloads'
import { restartService, deleteService, refreshDigest, refreshWorkloadDigest } from '@/api/mutations'
import { refreshGate } from '@/lib/refreshGate'
import { forceRefreshBlockedReason, forceRefreshEligible } from '@/lib/forceRefresh'
import { useActionGate } from '@/composables/useActionGate'
import { useCopyId } from '@/composables/useCopyId'
import { useMutateWithFeedback } from '@/composables/useMutateWithFeedback'
import { useRuntimeDrawerTarget, type RuntimeTab } from '@/composables/useRuntimeDrawerTarget'
import { useSession } from '@/composables/useSession'
import { Button } from '@/components/ui/button'
import StatusBadge from './StatusBadge.vue'
import TypeChip from './TypeChip.vue'
import UpdateBadge from './UpdateBadge.vue'
import ReleaseBadge from './ReleaseBadge.vue'
import ConditionBadge from './ConditionBadge.vue'
import NodeChip from './NodeChip.vue'
import ConfirmDangerDialog from './ConfirmDangerDialog.vue'
import ComposeRefreshDialog from './ComposeRefreshDialog.vue'
import RuntimeDrawer from './RuntimeDrawer.vue'

// This component renders the card and the dialogs it opens as siblings, so Vue has no single root
// to hand a parent's attributes to and silently drops them. The list pages address a card by
// attribute — the row id the keyboard focuses by, and the roving tabindex — so those have to be
// placed deliberately, on the card itself.
defineOptions({ inheritAttrs: false })

const props = defineProps<{
  workload: Workload
}>()

const { t } = useI18n()
const router = useRouter()
const mutateWithFeedback = useMutateWithFeedback()
const copyId = useCopyId()
const { isAdmin } = useSession()

const showConfirm = ref(false)
const showComposeRefresh = ref(false)
const { showRuntime, runtimeTab, openRuntime: openRuntimeTab } = useRuntimeDrawerTarget()

// The server decides the type; the card no longer infers it from a service's mode and stack, which
// could only ever describe Swarm services and guessed at the other two.
const workloadType = computed(() => props.workload.type)
const isStandalone = computed(() => props.workload.type === 'standalone')
const isSwarm = computed(() => props.workload.type === 'swarm')
const isCompose = computed(() => props.workload.type === 'compose')

// A Swarm workload's id is its service id, unchanged — that is what makes the existing service
// endpoints reachable from here. The other kinds carry an encoded identity no service endpoint
// understands, which is why their actions are held until the Compose work lands.
const serviceId = computed(() => (isSwarm.value ? props.workload.id : ''))

const stale = computed(() => props.workload.stale)

const isProtected = computed(() => props.workload.protected)

// Replicas only. The CPU figure that used to follow is not planned for the card
// (ui/workloads.md § Progressive enrichment): it is sampled on demand from the open detail page, so
// on the card it was a permanent —.
const subLine = computed(() => t('workloads.card.replicas', {
  running: props.workload.replicasRunning ?? 0,
  desired: props.workload.replicasDesired ?? 0,
}))

const computedStatus = computed(() => props.workload.status)

const driftFlags = computed(() => props.workload.flags ?? [])

// Mixed images have no single reference to show. Reporting one of them would be a confident answer
// to a question with no answer, so the card says so instead.
const imageLabel = computed(() =>
  props.workload.imageState === 'mixed'
    ? t('workloads.card.mixedImages', { count: props.workload.imageRefs?.length ?? 0 })
    : props.workload.imageRef,
)

// Shared with the detail page (lib/forceRefresh.ts) so both overflows offer the override for the
// same states and hide it where forcing cannot do anything — mixed images included.
const showForceRefresh = computed(() => forceRefreshEligible(props.workload))

// The primary refresh button appears when there is something to refresh to. A Compose workload
// reaches that state exactly as a Swarm service does — Phase 6.2 runs image checks against both —
// so the condition is the update state, not the kind. What differs is the endpoint behind it, which
// is what the gate below decides.
const showRefreshDigest = computed(() =>
  (isSwarm.value || isCompose.value) && props.workload.updateState === 'update-available',
)

// Is an update/rollback in flight? Gates Restart and Refresh digest (ui/workloads.md: "disabled
// while an update/rollback is in flight") — mirrors WorkloadDetailPage.vue's inFlight computed so
// the card and detail page never drift on when overlapping actions are blocked.
// completed/rollback_completed are terminal, not in-flight; an absent updateState means the
// service has no update history at all.
const inFlightUpdateStates = new Set(['updating', 'paused', 'rollback_started', 'rollback_paused'])
const inFlight = computed(() =>
  inFlightUpdateStates.has(props.workload.rolloutState ?? ''),
)

// Whether a refresh may be offered, and which operation it would be — decided by the shared gate so
// this card and the detail page cannot disagree about it. The server's own sentence wins over
// anything derived here: it already covers mixed images, an offline agent, a policy pin, a node with
// no Compose CLI and a missing registry credential, and it is what would refuse the request.
const gate = computed(() => refreshGate({
  workload: props.workload,
  isAdmin: isAdmin.value,
  inFlight: inFlight.value,
}))

const refreshDigestBlocked = computed(() => gate.value.blocked)
const refreshDigestBlockedHint = computed(() => {
  switch (gate.value.code) {
    case 'server':
      return gate.value.serverReason ?? ''
    case 'adminOnly':
      return t('workloads.card.hint.adminOnly')
    case 'inFlight':
      return t('workloads.card.hint.inFlight')
    case 'noCommand':
      return t('workloads.card.hint.refreshNoCommand')
    case 'unsupportedType':
      return t('workloads.card.hint.refreshUnsupported')
    default:
      return t('workloads.card.action.refreshDigest')
  }
})

// Force refresh overrides a policy, not a fact. The two policy reasons the server sends —
// "semver-pinned, a refresh needs an explicit override" and "monitor-only" — are exactly what this
// action exists to override, so gating on them would disable the override with the policy it
// overrides. What does block it comes from the helper the detail page uses too; the card knows
// reachability only through the projection's stale bit.
const forceRefreshReasonKey = computed(() => forceRefreshBlockedReason({
  reachability: stale.value ? 'offline' : 'reachable',
  isAdmin: isAdmin.value,
  inFlight: inFlight.value,
}))
const forceRefreshBlocked = computed(() => forceRefreshReasonKey.value !== null)
// eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys -- keys are the literal union in lib/forceRefresh.ts
const forceRefreshHint = computed(() => (forceRefreshReasonKey.value ? t(forceRefreshReasonKey.value) : null))

function navigateToDetail() {
  void router.push(`/workloads/${props.workload.id}`)
}

function handleKeyDown(e: KeyboardEvent) {
  if (e.key === 'Enter' || e.key === ' ') {
    e.preventDefault()
    navigateToDetail()
  }
}

async function handleRestart(e: Event) {
  e.stopPropagation()
  if (inFlight.value) return
  await mutateWithFeedback({
    run: () => restartService(serviceId.value),
    success: () => t('toast.workload.restartStarted', { name: props.workload.name }),
    successOptions: { actionLabel: t('common.action.viewInActivity'), actionTo: '/activity' },
    invalidate: () => [serviceKeys.detail(serviceId.value), auditKeys.all],
    errorFallback: () => t('toast.workload.restartError', { name: props.workload.name }),
  })
}

async function handleRemove() {
  await mutateWithFeedback({
    run: () => deleteService(serviceId.value),
    success: () => t('toast.workload.removeSuccess', { name: props.workload.name }),
    successOptions: { actionLabel: t('common.action.viewInActivity'), actionTo: '/activity' },
    invalidate: () => [serviceKeys.all, containerKeys.all, taskKeys.all, auditKeys.all],
    errorFallback: () => t('toast.workload.removeError', { name: props.workload.name }),
  })
}

function openRuntime(e: Event, tab: RuntimeTab) {
  e.stopPropagation()
  openRuntimeTab(tab)
}

async function handleCopyId(e: Event) {
  e.stopPropagation()
  await copyId(props.workload.id, t('toast.workload.idCopied'), t('toast.workload.idCopyError'))
}

// force is the policy override, which is deliberately not gated on the refresh gate: the two policy
// reasons it exists to override are reasons the gate reports as blocking, so consulting it here
// would disable the override with the very policy it overrides.
async function doRefreshDigest(force: boolean) {
  if (inFlight.value) return

  if (!force && refreshDigestBlocked.value) return

  await mutateWithFeedback({
    // Two operations behind one label. A Swarm refresh re-resolves the tag into the service spec
    // Docker then rolls out; a Compose one runs the pinned plugin on the node that owns the project,
    // and its id resolves on no service endpoint at all.
    run: () => (gate.value.kind === 'compose'
      ? refreshWorkloadDigest(props.workload.id)
      : refreshDigest(serviceId.value, force)),
    success: () => t('toast.workload.digestRefresh.success', { name: props.workload.name }),
    successOptions: { actionLabel: t('common.action.viewInActivity'), actionTo: '/activity' },
    invalidate: () => [
      ...(serviceId.value ? [serviceKeys.detail(serviceId.value)] : []),
      workloadKeys.all,
      auditKeys.all,
    ],
    errorFallback: () => t('toast.workload.digestRefresh.failed', { name: props.workload.name }),
  })
}

// A Compose refresh is confirmed first: it starts a child process on an operator's node against
// their own files, so it goes through the same dangerous-action preflight the detail page uses —
// and the preflight's whole content is the command that will run.
async function handleRefreshDigest(e: Event) {
  e.stopPropagation()

  if (gate.value.kind === 'compose') {
    showComposeRefresh.value = true

    return
  }

  await doRefreshDigest(false)
}

async function confirmComposeRefresh() {
  showComposeRefresh.value = false
  await doRefreshDigest(false)
}

async function handleForceRefresh(e: Event) {
  e.stopPropagation()
  await doRefreshDigest(true)
}

const staleTooltip = 'Agent offline — action unavailable'

// Icons sourced from the shared action def catalog (actions/actionDefs.ts) — the same defs
// the command palette's Actions group renders from.
const logsIcon = workloadActions.find((def) => def.id === 'logs')!.icon
const inspectIcon = workloadActions.find((def) => def.id === 'inspect')!.icon

function actionCtx(): WorkloadActionCtx {
  return { isBlocked: props.workload.stale, isAdmin: isAdmin.value }
}

function actionTarget(): WorkloadActionTarget {
  return { serviceId: serviceId.value, name: props.workload.name }
}

// Restart/remove dispatch to admin-only endpoints (server.go's adminRouter group) — gating
// sourced from the shared action def so the card and the command palette never drift.
const actionGate = useActionGate(workloadActions, actionTarget, actionCtx)
const { def: { icon: restartIcon }, blocked: restartGateBlocked, reason: restartHint } = actionGate('restart', (code) => {
  if (!isSwarm.value) return t('workloads.card.hint.swarmOnly')
  if (code === 'agentOffline') return staleTooltip
  if (code === 'adminOnly') return t('workloads.card.hint.adminOnly')
  if (inFlight.value) return t('workloads.card.hint.inFlight')
  return undefined
})
const restartDisabled = computed(
  () => !isSwarm.value || restartGateBlocked.value || inFlight.value,
)

const { def: { icon: removeIcon }, blocked: removeGateBlocked, reason: removeHint } = actionGate('remove', (code) => {
  if (!isSwarm.value) return t('workloads.card.hint.swarmOnly')
  if (code === 'agentOffline') return t('workloads.card.hint.agentOffline')
  if (code === 'adminOnly') return t('workloads.card.hint.adminOnly')
  if (isProtected.value) return t('workloads.card.hint.protected')
  return null
})
const removeBlocked = computed(
  () => !isSwarm.value || removeGateBlocked.value || isProtected.value,
)

// Logs, Inspect and Terminal open RuntimeDrawer with target-type="service" and this card's
// serviceId, which is empty for the two derived kinds. An empty service id is not a narrower
// request but an unfiltered one — listTasks drops a falsy filter — so Terminal would offer every
// running task in the cluster and auto-attach when exactly one came back. Their per-kind sources
// arrive with the instance actions in 4.6.
const logsDisabled = computed(() => !isSwarm.value || stale.value)
const logsHint = computed(() =>
  isSwarm.value ? staleTooltip : t('workloads.card.hint.swarmOnly'),
)

const inspectDisabled = computed(() => !isSwarm.value)

// Terminal gating sourced from the shared action def (actions/actionDefs.ts) so the card and
// the command palette never drift on when terminal access is blocked.
const { def: { icon: terminalIcon }, blocked: terminalGateBlocked, reason: terminalHint } = actionGate('terminal', (code) => {
  if (!isSwarm.value) return t('workloads.card.hint.swarmOnly')
  if (code === 'agentOffline') return t('workloads.card.hint.agentOffline')
  if (code === 'adminOnly') return t('workloads.card.hint.adminOnly')
  return null
})
const terminalDisabled = computed(() => !isSwarm.value || terminalGateBlocked.value)
</script>

<template>
  <article
    class="wcard"
    role="button"
    tabindex="0"
    :aria-label="t('workloads.card.openAriaLabel', { name: workload.name })"
    v-bind="$attrs"
    @click="navigateToDetail"
    @keydown="handleKeyDown"
  >
    <!-- Header -->
    <div class="wcard-h">
      <span class="si">
        <component
          :is="isStandalone ? Box : Boxes"
          :size="17"
          :stroke-width="1.75"
        />
      </span>
      <div class="wcard-id">
        <!-- Project is the unit people reason in ("is edge healthy?"), and a bare workload name does
             not carry it. Breadcrumbed onto the name line as a recessive prefix, capped so a long
             project can never squeeze the name out. -->
        <div class="nm">
          <span
            v-if="workload.project"
            class="proj"
            :title="workload.project"
          >{{ workload.project }}<span
            class="psep"
            aria-hidden="true"
          >/</span></span>
          <span class="nmt">{{ workload.name }}</span>
        </div>
        <div class="sub faint mono">
          {{ subLine }}
        </div>
      </div>
      <TypeChip :workload-type="workloadType" />
    </div>

    <!-- Status row -->
    <div class="wcard-status">
      <StatusBadge :status="computedStatus" />
      <!-- The runhold.group label, read-only. It sits on the status row rather than in the field
           grid because it is an identity of the workload, not a runtime reading, and the row
           already wraps. -->
      <span
        v-if="workload.group"
        class="wcard-group"
      >{{ workload.group }}</span>
      <ConditionBadge
        v-for="flag in driftFlags"
        :key="flag"
        :type="flag"
      />
    </div>

    <!-- Fields -->
    <div class="wcard-fields">
      <span class="fk">{{ t('common.field.image') }}</span>
      <span class="fv mono img">{{ imageLabel }}</span>
      <span class="fk">{{ t('common.field.update') }}</span>
      <span class="fv badge-row">
        <UpdateBadge
          :update-status="workload.updateState ?? undefined"
          :decision="workload.updateDecision ?? undefined"
          :reason="workload.updateReason ?? undefined"
          :stale="stale"
        />
        <!-- Suppressed beside a major-available update badge, which already names the newer
             version: two badges saying the same thing is noise, not emphasis. -->
        <ReleaseBadge
          v-if="workload.updateState !== 'major-available'"
          :release="workload.release"
        />
      </span>
      <span class="fk">{{ t('common.field.nodes') }}</span>
      <span class="fv">
        <span
          v-if="workload.nodes.length"
          class="nodechips"
        >
          <NodeChip
            v-for="n in workload.nodes"
            :key="n"
            :fallback="n"
          />
        </span>
        <span
          v-else
          class="faint"
        >—</span>
      </span>
    </div>

    <!-- Footer actions -->
    <div
      class="wcard-foot"
      @click.stop
    >
      <div
        class="qa"
        role="toolbar"
        :aria-label="t('workloads.card.actionsAriaLabel', { name: workload.name })"
      >
        <!-- Logs -->
        <span
          v-if="logsDisabled"
          :title="logsHint"
        >
          <Button
            variant="card-action"
            disabled
            :aria-label="t('workloads.card.action.logs')"
          >
            <component
              :is="logsIcon"
              :size="16"
            />
          </Button>
        </span>
        <Button
          v-else
          variant="card-action"
          :aria-label="t('workloads.card.action.logs')"
          :title="t('workloads.card.action.logs')"
          @click="openRuntime($event, 'logs')"
        >
          <component
            :is="logsIcon"
            :size="16"
          />
        </Button>

        <!-- Restart -->
        <span
          v-if="restartDisabled"
          :title="restartHint"
        >
          <Button
            variant="card-action"
            disabled
            :aria-label="t('workloads.card.action.restart')"
          >
            <component
              :is="restartIcon"
              :size="16"
            />
          </Button>
        </span>
        <Button
          v-else
          variant="card-action"
          :aria-label="t('workloads.card.action.restart')"
          :title="t('workloads.card.action.restart')"
          @click="handleRestart"
        >
          <component
            :is="restartIcon"
            :size="16"
          />
        </Button>

        <!-- Overflow ⋯ -->
        <RootDropdownMenu>
          <RootDropdownMenuTrigger
            as-child
            @click.stop
          >
            <Button
              variant="card-action"
              :aria-label="t('workloads.card.action.moreActions')"
              :title="t('workloads.card.action.moreActions')"
            >
              <MoreHorizontal :size="16" />
            </Button>
          </RootDropdownMenuTrigger>
          <DropdownMenuPortal>
            <RootDropdownMenuContent
              class="ovf-menu"
              align="end"
              :side-offset="6"
              @click.stop
            >
              <!-- Inspect — Swarm only until the per-kind sources land (4.6) -->
              <RootDropdownMenuItem
                as-child
                :disabled="inspectDisabled"
                @select.prevent
              >
                <button
                  class="ovf-item"
                  :disabled="inspectDisabled || undefined"
                  @click="openRuntime($event, 'inspect')"
                >
                  <component
                    :is="inspectIcon"
                    :size="15"
                  />
                  {{ t('workloads.card.action.inspect') }}
                  <span
                    v-if="inspectDisabled"
                    class="ovf-hint"
                  >{{ t('workloads.card.hint.swarmOnly') }}</span>
                </button>
              </RootDropdownMenuItem>

              <!-- Terminal -->
              <RootDropdownMenuItem
                as-child
                :disabled="terminalDisabled"
                @select.prevent
              >
                <button
                  class="ovf-item"
                  :disabled="terminalDisabled || undefined"
                  @click="openRuntime($event, 'terminal')"
                >
                  <component
                    :is="terminalIcon"
                    :size="15"
                  />
                  {{ t('workloads.card.action.terminal') }}
                  <span
                    v-if="terminalHint"
                    class="ovf-hint"
                  >{{ terminalHint }}</span>
                </button>
              </RootDropdownMenuItem>

              <!-- Copy workload ID — always enabled -->
              <RootDropdownMenuItem
                as-child
                @select.prevent
              >
                <button
                  class="ovf-item"
                  @click="handleCopyId"
                >
                  <Copy :size="15" />
                  {{ t('workloads.card.action.copyId') }}
                </button>
              </RootDropdownMenuItem>

              <!-- Force refresh against policy — only for Pinned/Monitor (v0.2). -->
              <RootDropdownMenuItem
                v-if="showForceRefresh"
                as-child
                :disabled="forceRefreshBlocked"
                @select.prevent
              >
                <button
                  class="ovf-item"
                  :disabled="forceRefreshBlocked || undefined"
                  @click="handleForceRefresh"
                >
                  <RefreshCw :size="15" />
                  {{ t('workloads.card.action.forceRefresh') }}
                  <span
                    v-if="forceRefreshHint"
                    class="ovf-hint"
                  >{{ forceRefreshHint }}</span>
                </button>
              </RootDropdownMenuItem>

              <!-- Stop is an instance action (4.6) and has no dispatch yet, so it is not offered:
                   an enabled control that does nothing is worse than an absent one. -->

              <RootDropdownMenuSeparator class="ovf-sep" />

              <!-- Remove — danger -->
              <RootDropdownMenuItem
                as-child
                :disabled="removeBlocked"
                @select.prevent
              >
                <button
                  class="ovf-item danger"
                  :disabled="removeBlocked || undefined"
                  @click="showConfirm = true"
                >
                  <component
                    :is="removeIcon"
                    :size="15"
                  />
                  {{ t('workloads.card.action.remove') }}
                  <span
                    v-if="removeHint"
                    class="ovf-hint"
                  >{{ removeHint }}</span>
                </button>
              </RootDropdownMenuItem>
            </RootDropdownMenuContent>
          </DropdownMenuPortal>
        </RootDropdownMenu>
      </div>

      <!-- Refresh digest — conditional primary, right-aligned -->
      <span
        v-if="showRefreshDigest && refreshDigestBlocked"
        class="refresh-primary"
        :title="refreshDigestBlockedHint"
      >
        <Button
          variant="default"
          size="sm"
          disabled
        >
          <RefreshCw :size="14" />
          {{ t('workloads.card.action.refreshDigest') }}
        </Button>
      </span>
      <Button
        v-else-if="showRefreshDigest"
        variant="default"
        size="sm"
        class="refresh-primary"
        :title="t('workloads.card.action.refreshDigest')"
        @click="handleRefreshDigest"
      >
        <RefreshCw :size="14" />
        {{ t('workloads.card.action.refreshDigest') }}
      </Button>
    </div>
  </article>

  <ConfirmDangerDialog
    :open="showConfirm"
    :title="t('workloads.dialog.removeTitle')"
    :description="t('workloads.dialog.removeDescription', { name: workload.name })"
    :confirm-label="t('workloads.dialog.removeConfirm')"
    :protected="isProtected"
    :what-will-happen="[
      { kind: 'destructive', text: t('dialogs.confirm.whatWillHappen.serviceRemove.specRemoved') },
      { kind: 'destructive', text: t('dialogs.confirm.whatWillHappen.serviceRemove.tasksTerminated') },
      { kind: 'info', text: t('dialogs.confirm.whatWillHappen.serviceRemove.auditRecorded') },
    ]"
    @confirm="handleRemove"
    @cancel="showConfirm = false"
  />

  <ComposeRefreshDialog
    :open="showComposeRefresh"
    :workload="workload"
    @confirm="confirmComposeRefresh"
    @cancel="showComposeRefresh = false"
  />

  <RuntimeDrawer
    :open="showRuntime"
    target-type="service"
    :target-id="serviceId"
    :title="workload.name"
    :subtitle="workload.imageRef"
    :initial-tab="runtimeTab"
    @close="showRuntime = false"
  />
</template>

<style scoped>
.wcard {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
  text-align: left;
  background: var(--surface-2);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
  padding: var(--space-3-5) var(--space-4) var(--space-3);
  min-width: 0;
  cursor: pointer;
  transition:
    border-color var(--dur-fast) var(--ease-out),
    background var(--dur-fast) var(--ease-out),
    box-shadow var(--dur-fast) var(--ease-out);
}

.wcard:hover {
  border-color: var(--border-default);
  background: var(--surface-1);
  box-shadow: var(--shadow-sm);
}

.wcard:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: 2px;
}

.wcard-h {
  display: flex;
  align-items: center;
  gap: var(--space-3);
}

.si {
  width: 32px;
  height: 32px;
  flex: none;
  border-radius: var(--radius-md);
  background: var(--surface-3);
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--fg-subtle);
}

.wcard-id {
  flex: 1;
  min-width: 0;
}

.nm {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  font-weight: var(--weight-semibold);
  font-size: var(--text-md);
  color: var(--fg);
  min-width: 0;
}

/* console.css .wcard-id .nm .proj/.psep/.nmt */
.proj {
  flex: 0 1 auto;
  min-width: 0;
  max-width: 45%;
  color: var(--fg-subtle);
  font-weight: var(--weight-regular);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.psep {
  color: var(--fg-faint);
  margin-left: var(--space-1-5);
}

.nmt {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.sub {
  font-size: var(--text-caption);
  margin-top: var(--space-0-5);
  color: var(--fg-subtle);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mono {
  font-family: var(--font-mono);
}

.faint {
  color: var(--fg-faint);
}

.wcard-status {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-2);
}

/* Deliberately quieter than StatusBadge and ConditionBadge beside it: the group is a label an
   operator declared, not a condition that needs attention. Same shape as TypeChip so the two read
   as the same class of thing. */
.wcard-group {
  display: inline-flex;
  align-items: center;
  height: 20px;
  max-width: 14ch;
  padding: 0 var(--space-2);
  font-size: var(--text-micro);
  font-weight: var(--weight-semibold);
  border-radius: var(--radius-xs);
  border: 1px solid var(--border-subtle);
  background: var(--surface-3);
  color: var(--fg-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.badge-row {
  display: flex;
  align-items: center;
  gap: var(--space-1-5);
  flex-wrap: wrap;
}

.wcard-fields {
  display: grid;
  grid-template-columns: auto 1fr;
  gap: var(--space-2) var(--space-3-5);
  align-items: center;
}

.fk {
  font-family: var(--font-cond);
  font-size: var(--text-nano);
  font-weight: var(--weight-semibold);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  color: var(--fg-faint);
}

.fv {
  font-size: var(--text-caption);
  color: var(--fg);
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.fv.mono {
  font-family: var(--font-mono);
  color: var(--fg-muted);
  font-size: var(--text-caption);
}

.img {
  font-size: var(--text-caption);
}

.nodechips {
  display: flex;
  gap: var(--space-1-5);
  flex-wrap: wrap;
}

.wcard-foot {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  margin-top: auto;
  padding-top: var(--space-2-5);
  border-top: 1px solid var(--border-subtle);
}

.qa {
  display: flex;
  align-items: center;
  gap: var(--space-1-5);
  flex-wrap: wrap;
}

.refresh-primary {
  margin-left: auto;
}
</style>
