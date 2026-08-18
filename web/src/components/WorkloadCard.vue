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
import { useQueryClient } from '@tanstack/vue-query'
import { Box, Boxes, Copy, MoreHorizontal, RefreshCw, Square } from '@lucide/vue'
import { workloadActions, type WorkloadActionCtx, type WorkloadActionTarget } from '@/actions/actionDefs'
import {
  DropdownMenuRoot as RootDropdownMenu,
  DropdownMenuTrigger as RootDropdownMenuTrigger,
  DropdownMenuPortal,
  DropdownMenuContent as RootDropdownMenuContent,
  DropdownMenuItem as RootDropdownMenuItem,
  DropdownMenuSeparator as RootDropdownMenuSeparator,
} from 'reka-ui'
import type { Service } from '@/api/services'
import { serviceKeys } from '@/api/services'
import { containerKeys } from '@/api/containers'
import { taskKeys } from '@/api/tasks'
import { auditKeys } from '@/api/audit'
import { restartService, deleteService, refreshDigest } from '@/api/mutations'
import { errorMessage } from '@/api/client'
import { useToast } from '@/composables/useToast'
import { useSession } from '@/composables/useSession'
import { serviceStatus } from '@/lib/serviceStatus'
import { Button } from '@/components/ui/button'
import StatusBadge from './StatusBadge.vue'
import TypeChip from './TypeChip.vue'
import UpdateBadge from './UpdateBadge.vue'
import ConditionBadge from './ConditionBadge.vue'
import NodeChip from './NodeChip.vue'
import ConfirmDangerDialog from './ConfirmDangerDialog.vue'
import RuntimeDrawer from './RuntimeDrawer.vue'

type RuntimeTab = 'logs' | 'terminal' | 'inspect'

const props = defineProps<{
  service: Service
  stale?: boolean
  nodeIds?: string[]
}>()

const { t } = useI18n()
const router = useRouter()
const queryClient = useQueryClient()
const toast = useToast()
const { isAdmin } = useSession()

const showConfirm = ref(false)
const showRuntime = ref(false)
const runtimeTab = ref<RuntimeTab>('inspect')

const isProtected = computed(() => props.service.labels?.['runhold.protect'] === 'true')
// fallow-ignore-next-line complexity
const isStandalone = computed(() =>
  props.service.mode !== 'replicated' &&
  props.service.mode !== 'global' &&
  props.service.mode !== 'replicated-job' &&
  props.service.mode !== 'global-job' &&
  !props.service.stackName,
)

// fallow-ignore-next-line complexity
const workloadType = computed(() => {
  if (
    props.service.mode === 'replicated' ||
    props.service.mode === 'global' ||
    props.service.mode === 'replicated-job' ||
    props.service.mode === 'global-job'
  ) return 'swarm' as const
  if (props.service.stackName) return 'compose' as const
  return 'standalone' as const
})

const subLine = computed(() => {
  const r = props.service.replicasRunning ?? 0
  const d = props.service.replicasDesired ?? 0
  return `${r}/${d} · —`
})

const computedStatus = computed(() => serviceStatus(props.service))

const driftFlags = computed(() => props.service.flags ?? [])

const overridableStates = ['semver-pinned', 'monitor']

const showForceRefresh = computed(() => {
  const u = props.service.updateState
  return !!u && overridableStates.includes(u)
})

const showRefreshDigest = computed(() =>
  props.service.updateState === 'update-available',
)

// Is an update/rollback in flight? Gates Restart and Refresh digest (ui/workloads.md: "disabled
// while an update/rollback is in flight") — mirrors WorkloadDetailPage.vue's inFlight computed so
// the card and detail page never drift on when overlapping actions are blocked.
// completed/rollback_completed are terminal, not in-flight; an absent updateState means the
// service has no update history at all.
const inFlightUpdateStates = new Set(['updating', 'paused', 'rollback_started', 'rollback_paused'])
const inFlight = computed(() => {
  const state = props.service.forensics?.updateState
  return !!state && inFlightUpdateStates.has(state)
})

// Refresh digest and Force refresh both dispatch to admin-only endpoints (server.go's adminRouter
// group), so both must gate on isAdmin too — not just agent-offline/in-flight — or a viewer sees
// an enabled button that 403s on click.
const refreshDigestBlocked = computed(() => props.stale === true || !isAdmin.value || inFlight.value)
const refreshDigestBlockedHint = computed(() => {
  if (props.stale) return staleTooltip
  if (!isAdmin.value) return t('workloads.card.hint.adminOnly')
  return t('workloads.card.hint.inFlight')
})

function navigateToDetail() {
  void router.push(`/workloads/${props.service.serviceId}`)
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
  try {
    await restartService(props.service.serviceId)
    toast.success(t('toast.workload.restartStarted', { name: props.service.name }), {
      actionLabel: t('common.action.viewInActivity'),
      actionTo: '/activity',
    })
    void queryClient.invalidateQueries({ queryKey: serviceKeys.detail(props.service.serviceId) })
    void queryClient.invalidateQueries({ queryKey: auditKeys.all })
  } catch (err) {
    toast.error(errorMessage(err, t('toast.workload.restartError', { name: props.service.name })))
  }
}

async function handleRemove() {
  try {
    await deleteService(props.service.serviceId)
    toast.success(t('toast.workload.removeSuccess', { name: props.service.name }), { actionLabel: t('common.action.viewInActivity'), actionTo: '/activity' })
    void queryClient.invalidateQueries({ queryKey: serviceKeys.all })
    void queryClient.invalidateQueries({ queryKey: containerKeys.all })
    void queryClient.invalidateQueries({ queryKey: taskKeys.all })
    void queryClient.invalidateQueries({ queryKey: auditKeys.all })
  } catch (err) {
    toast.error(errorMessage(err, t('toast.workload.removeError', { name: props.service.name })))
  }
}

function openRuntime(e: Event, tab: RuntimeTab) {
  e.stopPropagation()
  runtimeTab.value = tab
  showRuntime.value = true
}

async function handleCopyId(e: Event) {
  e.stopPropagation()
  try {
    await navigator.clipboard.writeText(props.service.serviceId)
    toast.success(t('toast.workload.idCopied'))
  } catch {
    toast.error(t('toast.workload.idCopyError'))
  }
}

async function doRefreshDigest(force: boolean) {
  if (inFlight.value) return
  try {
    await refreshDigest(props.service.serviceId, force)
    toast.success(t('toast.workload.digestRefresh.success', { name: props.service.name }), {
      actionLabel: t('common.action.viewInActivity'),
      actionTo: '/activity',
    })
    void queryClient.invalidateQueries({ queryKey: serviceKeys.detail(props.service.serviceId) })
    void queryClient.invalidateQueries({ queryKey: auditKeys.all })
  } catch (err) {
    toast.error(errorMessage(err, t('toast.workload.digestRefresh.failed', { name: props.service.name })))
  }
}

async function handleRefreshDigest(e: Event) {
  e.stopPropagation()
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
  return { isBlocked: props.stale === true, isAdmin: isAdmin.value }
}

function actionTarget(): WorkloadActionTarget {
  return { serviceId: props.service.serviceId, name: props.service.name }
}

// Restart/remove dispatch to admin-only endpoints (server.go's adminRouter group) — gating
// sourced from the shared action def so the card and the command palette never drift.
const restartActionDef = workloadActions.find((def) => def.id === 'restart')!
const restartIcon = restartActionDef.icon
const restartReasonCode = computed(() => restartActionDef.blockedReason(actionTarget(), actionCtx()))
const restartDisabled = computed(() => !!restartReasonCode.value || inFlight.value)
const restartHint = computed(() => {
  if (restartReasonCode.value === 'agentOffline') return staleTooltip
  if (restartReasonCode.value === 'adminOnly') return t('workloads.card.hint.adminOnly')
  if (inFlight.value) return t('workloads.card.hint.inFlight')
  return undefined
})

const removeActionDef = workloadActions.find((def) => def.id === 'remove')!
const removeIcon = removeActionDef.icon
const removeReasonCode = computed(() => removeActionDef.blockedReason(actionTarget(), actionCtx()))
const removeBlocked = computed(() => !!removeReasonCode.value || isProtected.value)
const removeHint = computed(() => {
  if (removeReasonCode.value === 'agentOffline') return t('workloads.card.hint.agentOffline')
  if (removeReasonCode.value === 'adminOnly') return t('workloads.card.hint.adminOnly')
  return null
})

// Terminal gating sourced from the shared action def (actions/actionDefs.ts) so the card and
// the command palette never drift on when terminal access is blocked.
const terminalActionDef = workloadActions.find((def) => def.id === 'terminal')!
const terminalIcon = terminalActionDef.icon
const terminalReasonCode = computed(() => terminalActionDef.blockedReason(actionTarget(), actionCtx()))
const terminalDisabled = computed(() => !!terminalReasonCode.value)
const terminalHint = computed(() => {
  if (terminalReasonCode.value === 'agentOffline') return t('workloads.card.hint.agentOffline')
  if (terminalReasonCode.value === 'adminOnly') return t('workloads.card.hint.adminOnly')
  return null
})
</script>

<template>
  <article
    class="wcard"
    role="button"
    tabindex="0"
    :aria-label="t('workloads.card.openAriaLabel', { name: service.name })"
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
        <div class="nm">
          {{ service.name }}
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
      <ConditionBadge
        v-for="flag in driftFlags"
        :key="flag"
        :type="flag"
      />
    </div>

    <!-- Fields -->
    <div class="wcard-fields">
      <span class="fk">{{ t('common.field.image') }}</span>
      <span class="fv mono img">{{ service.imageRef }}</span>
      <span class="fk">{{ t('common.field.update') }}</span>
      <span class="fv">
        <UpdateBadge
          :update-status="service.updateState ?? 'current'"
          :decision="service.decision ?? undefined"
          :reason="service.reason ?? undefined"
          :stale="stale"
        />
      </span>
      <span class="fk">{{ t('common.field.nodes') }}</span>
      <span class="fv">
        <span
          v-if="nodeIds && nodeIds.length"
          class="nodechips"
        >
          <NodeChip
            v-for="n in nodeIds"
            :key="n"
            :node-id="n"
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
        :aria-label="t('workloads.card.actionsAriaLabel', { name: service.name })"
      >
        <!-- Logs -->
        <span
          v-if="stale"
          :title="staleTooltip"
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
              <!-- Inspect — always enabled -->
              <RootDropdownMenuItem
                as-child
                @select.prevent
              >
                <button
                  class="ovf-item"
                  @click="openRuntime($event, 'inspect')"
                >
                  <component
                    :is="inspectIcon"
                    :size="15"
                  />
                  {{ t('workloads.card.action.inspect') }}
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

              <!-- Force refresh against policy — only for Pinned/Monitor (v0.2). Major lands v0.7. -->
              <RootDropdownMenuItem
                v-if="showForceRefresh"
                as-child
                :disabled="refreshDigestBlocked"
                @select.prevent
              >
                <button
                  class="ovf-item"
                  :disabled="refreshDigestBlocked || undefined"
                  @click="handleForceRefresh"
                >
                  <RefreshCw :size="15" />
                  {{ t('workloads.card.action.forceRefresh') }}
                  <span
                    v-if="refreshDigestBlocked"
                    class="ovf-hint"
                  >{{ refreshDigestBlockedHint }}</span>
                </button>
              </RootDropdownMenuItem>

              <!-- Stop — standalone and compose workloads (v0.6+) -->
              <RootDropdownMenuItem
                v-if="workloadType !== 'swarm'"
                as-child
                :disabled="stale"
                @select.prevent
              >
                <button
                  class="ovf-item"
                  :disabled="stale || undefined"
                >
                  <Square :size="15" />
                  {{ t('workloads.card.action.stop') }}
                  <span
                    v-if="stale"
                    class="ovf-hint"
                  >{{ t('workloads.card.hint.agentOffline') }}</span>
                </button>
              </RootDropdownMenuItem>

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
    :description="t('workloads.dialog.removeDescription', { name: service.name })"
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

  <RuntimeDrawer
    :open="showRuntime"
    target-type="service"
    :target-id="service.serviceId"
    :title="service.name"
    :subtitle="service.imageRef"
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
  font-weight: var(--weight-semibold);
  font-size: var(--text-md);
  color: var(--fg);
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
