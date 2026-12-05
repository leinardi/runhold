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
import { computed } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { Box, Boxes, Copy, MoreHorizontal, RefreshCw } from '@lucide/vue'
import { actionRoute, workloadActions, type WorkloadActionCtx, type WorkloadActionTarget } from '@/actions/actionDefs'
import {
  DropdownMenuRoot as RootDropdownMenu,
  DropdownMenuTrigger as RootDropdownMenuTrigger,
  DropdownMenuPortal,
  DropdownMenuContent as RootDropdownMenuContent,
  DropdownMenuItem as RootDropdownMenuItem,
  DropdownMenuSeparator as RootDropdownMenuSeparator,
} from 'reka-ui'
import type { Workload } from '@/api/workloads'
import { forceRefreshBlockedReason, forceRefreshEligible } from '@/lib/forceRefresh'
import { workloadBadgeStatus } from '@/lib/workloadStatus'
import { MENU_COLLISION_PADDING } from '@/lib/menu'
import { useActionGate } from '@/composables/useActionGate'
import { useCopyId } from '@/composables/useCopyId'
import { useWorkloadCardActions } from '@/composables/useWorkloadCardActions'
import { keepRuntimePanelFocus, openRuntimePanel } from '@/composables/useRuntimePanel'
import type { RuntimeTab } from '@/lib/runtimePanelTarget'
import { useSession } from '@/composables/useSession'
import { Button } from '@/components/ui/button'
import BlockedBtn from '@/components/BlockedBtn.vue'
import CardActionBtn from '@/components/CardActionBtn.vue'
import StatusBadge from './StatusBadge.vue'
import TypeChip from './TypeChip.vue'
import UpdateBadge from './UpdateBadge.vue'
import ReleaseBadge from './ReleaseBadge.vue'
import ConditionBadge from './ConditionBadge.vue'
import HealthPill from './HealthPill.vue'
import NodeChip from './NodeChip.vue'
import WorkloadCardDialogs from './WorkloadCardDialogs.vue'
import { workloadImageLabel } from '@/lib/mixedImages'
import { cardReplicasLabel } from '@/lib/workloadReplicas'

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
const copyId = useCopyId()
const { isAdmin } = useSession()

const {
  dialog, isSwarm, serviceId, gate,
  handleRestart, confirmRestart, confirmRemove, handleRefreshDigest, handleForceRefresh, confirmRefresh,
} = useWorkloadCardActions(() => props.workload)

// The server decides the type; the card no longer infers it from a service's mode and stack, which
// could only ever describe Swarm services and guessed at the other two.
const workloadType = computed(() => props.workload.type)
const isStandalone = computed(() => props.workload.type === 'standalone')
const isCompose = computed(() => props.workload.type === 'compose')

const stale = computed(() => props.workload.stale)
const isProtected = computed(() => props.workload.protected)

// Replicas only. The CPU figure that used to follow is not planned for the card
// (ui/workloads.md § Progressive enrichment): it is sampled on demand from the open detail page, so
// on the card it was a permanent —.
const subLine = computed(() => cardReplicasLabel(props.workload, t))

// The rollout in flight over the replica-derived status, agreeing with the tier the card sorts in.
const computedStatus = computed(() => workloadBadgeStatus(props.workload))

const imageLabel = computed(() => workloadImageLabel(props.workload, t))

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

// The server's own sentence wins over anything derived here: it already covers mixed images, an
// offline agent, a policy pin, a node with no Compose CLI and a missing registry credential, and it
// is what would refuse the request.
const refreshDigestBlocked = computed(() => gate.value.blocked)
const refreshDigestBlockedHint = computed(() => {
  switch (gate.value.code) {
    case 'server':
      return gate.value.serverReason ?? ''
    case 'adminOnly':
      return t('common.adminRequired')
    case 'inFlight':
      return t('workloads.card.hint.inFlight')
    case 'updatePaused':
      return t('workloads.card.hint.refreshUpdatePaused')
    case 'rollbackPaused':
      return t('workloads.card.hint.refreshRollbackPaused')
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
  rolloutState: props.workload.rolloutState,
}))
const forceRefreshBlocked = computed(() => forceRefreshReasonKey.value !== null)
// eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys -- keys are the literal union in lib/forceRefresh.ts
const forceRefreshHint = computed(() => (forceRefreshReasonKey.value ? t(forceRefreshReasonKey.value) : null))

function navigateToDetail() {
  void router.push(`/workloads/${props.workload.id}`)
}

function handleKeyDown(e: KeyboardEvent) {
  // Only the card's own keys: Enter on a footer action is that action's, refused or not.
  if (e.target !== e.currentTarget) return
  if (e.key === 'Enter' || e.key === ' ') {
    e.preventDefault()
    navigateToDetail()
  }
}

function openRuntime(e: Event, tab: RuntimeTab) {
  e.stopPropagation()
  // A container-backed workload's runtime panel opens on its sole container, which the detail page
  // resolves (?runtime=logs|terminal|inspect).
  if (!isSwarm.value) return void router.push(actionRoute(`/workloads/${props.workload.id}`, runtimeDefs[tab]))
  const { name: title, imageRef: subtitle } = props.workload
  openRuntimePanel({ kind: 'runtime', targetType: 'service', targetId: serviceId.value, title, subtitle, tab }, e.currentTarget as HTMLElement)
}

async function handleCopyId(e: Event) {
  e.stopPropagation()
  await copyId(props.workload.id, t('toast.workload.idCopied'), t('toast.workload.idCopyError'))
}

// Icons sourced from the shared action def catalog (actions/actionDefs.ts) — the same defs
// the command palette's Actions group renders from.
const logsDef = workloadActions.find((def) => def.id === 'logs')!
const inspectDef = workloadActions.find((def) => def.id === 'inspect')!
const inspectIcon = inspectDef.icon
const runtimeDefs = {
  logs: logsDef,
  inspect: inspectDef,
  terminal: workloadActions.find((def) => def.id === 'terminal')!,
}

function actionCtx(): WorkloadActionCtx {
  return { isBlocked: props.workload.stale, isAdmin: isAdmin.value, rolloutState: props.workload.rolloutState ?? null, replicasRunning: props.workload.replicasRunning ?? null }
}

function actionTarget(): WorkloadActionTarget {
  return { serviceId: serviceId.value, name: props.workload.name }
}

// Restart/remove dispatch to admin-only endpoints (server.go's adminRouter group) — gating
// sourced from the shared action def so the card and the command palette never drift.
const actionGate = useActionGate(workloadActions, actionTarget, actionCtx)
// A Compose or standalone workload's Logs, Terminal, Inspect, Restart and Remove are its sole
// container's, which the detail page resolves (?runtime=…, ?confirm=…), as its action bar does; with
// several there is no single target, and each is acted on from its row there (workloads.md § One
// unambiguous target).
const instanceReason = computed(() => (isSwarm.value || props.workload.replicasDesired === 1 ? undefined : t('workloads.detail.actionReason.useInstanceActions')))

const { def: restartDef, blocked: restartGateBlocked, reason: restartHint } = actionGate('restart', (code) => {
  if (code === 'agentOffline') return t('workloads.detail.actionReason.agentOffline')
  if (instanceReason.value) return instanceReason.value
  if (code === 'adminOnly') return t('common.adminRequired')
  if (code === 'updateInFlight') return t('workloads.card.hint.inFlight')
  if (code === 'updatePaused') return t('workloads.card.hint.updatePaused')
  if (code === 'rollbackPaused') return t('workloads.card.hint.rollbackPaused')
  return undefined
})
const restartDisabled = computed(() => !!instanceReason.value || restartGateBlocked.value)

const { def: removeDef, blocked: removeGateBlocked, reason: removeHint } = actionGate('remove', (code) => {
  if (code === 'agentOffline') return t('workloads.card.hint.agentOffline')
  if (instanceReason.value) return instanceReason.value
  if (code === 'adminOnly') return t('common.adminRequired')
  if (isProtected.value) return t('workloads.card.hint.protected')
  return null
})
const removeIcon = removeDef.icon
// Not disabled when protected: Remove opens the blocked preflight, where an admin may override.
const removeBlocked = computed(() => !!instanceReason.value || removeGateBlocked.value)

function handleRemove() {
  // A container-backed workload's removal is its sole container's: the detail page's instance
  // confirmation carries the Compose recreation warning and the protect-label override.
  if (!isSwarm.value) return void router.push(actionRoute(`/workloads/${props.workload.id}`, removeDef))
  dialog.value = 'remove'
}

// A Swarm card opens the runtime panel on its service. A container-backed one has no service id, and
// an empty one is not a narrower request but an unfiltered one — listTasks drops a falsy filter — so
// its Logs, Terminal and Inspect go through the detail page, which names the container (openRuntime).
const logsDisabled = computed(() => !!instanceReason.value || stale.value)
const logsHint = computed(() => (stale.value ? t('workloads.detail.actionReason.agentOffline') : instanceReason.value))

const inspectDisabled = computed(() => !isSwarm.value && (stale.value || !!instanceReason.value))
const inspectHint = computed(() => {
  if (isSwarm.value) return undefined
  return stale.value ? t('workloads.card.hint.agentOffline') : instanceReason.value
})

// Terminal gating sourced from the shared action def (actions/actionDefs.ts) so the card and
// the command palette never drift on when terminal access is blocked.
const { def: { icon: terminalIcon }, blocked: terminalGateBlocked, reason: terminalHint } = actionGate('terminal', (code) => {
  if (code === 'agentOffline') return t('workloads.card.hint.agentOffline')
  if (instanceReason.value) return instanceReason.value
  if (code === 'adminOnly') return t('common.adminRequired')
  return code === 'noRunningTask' ? t('workloads.card.hint.noRunningTask') : null
})
const terminalDisabled = computed(() => !!instanceReason.value || terminalGateBlocked.value)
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
      <HealthPill :health="workload.health" />
      <!-- The runhold.group label, read-only. It sits on the status row rather than in the field
           grid because it is an identity of the workload, not a runtime reading, and the row
           already wraps. -->
      <span
        v-if="workload.group"
        class="wcard-group"
      >{{ workload.group }}</span>
      <ConditionBadge
        v-for="flag in workload.flags ?? []"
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
          :release="workload.release"
        />
        <!-- Suppressed beside a major-available update badge, which already names the version. -->
        <ReleaseBadge
          v-if="workload.updateState !== 'major-available'"
          :release="workload.release"
        />
      </span>
      <span class="fk">{{ t('common.field.nodes', workload.nodes.length) }}</span>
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
        <CardActionBtn
          :label="t('workloads.card.action.logsFor', { name: workload.name })"
          :icon="logsDef.icon"
          :blocked="logsDisabled"
          :reason="logsHint"
          @click="openRuntime($event, 'logs')"
        />

        <!-- Restart -->
        <CardActionBtn
          :label="t('workloads.card.action.restartNamed', { name: workload.name })"
          :icon="restartDef.icon"
          :blocked="restartDisabled"
          :reason="restartHint"
          @click="handleRestart"
        />

        <!-- Overflow ⋯ -->
        <RootDropdownMenu>
          <RootDropdownMenuTrigger
            as-child
            @click.stop
          >
            <Button
              variant="card-action"
              :aria-label="t('workloads.card.action.moreActions', { name: workload.name })"
              :title="t('workloads.card.action.moreActions', { name: workload.name })"
            >
              <MoreHorizontal :size="16" />
            </Button>
          </RootDropdownMenuTrigger>
          <DropdownMenuPortal>
            <RootDropdownMenuContent
              class="ovf-menu"
              align="end"
              :side-offset="6"
              :collision-padding="MENU_COLLISION_PADDING"
              @click.stop
              @close-auto-focus="keepRuntimePanelFocus"
            >
              <!-- Inspect -->
              <RootDropdownMenuItem
                as-child
                :disabled="inspectDisabled"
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
                    v-if="inspectHint"
                    class="ovf-hint"
                  >{{ inspectHint }}</span>
                </button>
              </RootDropdownMenuItem>

              <!-- Terminal -->
              <RootDropdownMenuItem
                as-child
                :disabled="terminalDisabled"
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
                  @click="handleRemove"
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
      <BlockedBtn
        v-if="showRefreshDigest && refreshDigestBlocked"
        v-slot="{ describedBy }"
        class="refresh-primary"
        :reason="refreshDigestBlockedHint"
        tip-end
      >
        <Button
          variant="default"
          size="sm"
          aria-disabled="true"
          :aria-describedby="describedBy"
        >
          <RefreshCw :size="14" />
          {{ t('workloads.card.action.refreshDigest') }}
        </Button>
      </BlockedBtn>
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

  <WorkloadCardDialogs
    v-model:dialog="dialog"
    :workload="workload"
    @restart="confirmRestart"
    @remove="confirmRemove"
    @refresh="confirmRefresh"
  />
</template>

<style scoped>
.wcard {
  display: flex;
  flex-direction: column;
  gap: var(--density-cell-padding-y);
  text-align: left;
  background: var(--surface-2);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
  padding: calc(var(--density-cell-padding-y) + var(--space-0-5)) var(--space-4) var(--density-cell-padding-y);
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
  font-size: var(--text-sm);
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
  padding-top: var(--space-3);
  border-top: 1px solid var(--border-subtle);
}

.qa {
  display: flex;
  align-items: center;
  gap: var(--space-1-5);
  flex-wrap: wrap;
}

.refresh-primary { margin-left: auto; }
</style>
