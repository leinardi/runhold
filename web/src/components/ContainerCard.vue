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
import { useQuery } from '@tanstack/vue-query'
import CardActionBtn from '@/components/CardActionBtn.vue'
import { containerActions, type ContainerActionCtx, type ContainerActionTarget } from '@/actions/actionDefs'
import { containerKeys, type Container } from '@/api/containers'
import { agentKeys, listAgents } from '@/api/agents'
import { auditKeys } from '@/api/audit'
import { restartContainer } from '@/api/mutations'
import { useActionGate } from '@/composables/useActionGate'
import { useMutateWithFeedback } from '@/composables/useMutateWithFeedback'
import { openRuntimePanel } from '@/composables/useRuntimePanel'
import type { RuntimeTab } from '@/lib/runtimePanelTarget'
import { useSession } from '@/composables/useSession'
import StatusBadge from './StatusBadge.vue'
import TypeChip from './TypeChip.vue'
import ConditionBadge from './ConditionBadge.vue'
import NodeChip from './NodeChip.vue'
import UpdateBadge, { type UpdateBadgeProps } from './UpdateBadge.vue'
import ContainerActionDialog from './confirm/ContainerActionDialog.vue'
import { formatUptime } from '@/composables/useTimeFormat'
import { NO_VALUE } from '@/lib/statsFormat'
import { containerStatus as statusOf, hasContainerEnded, isLiveContainer } from '@/lib/containerStatus'
import { readableTaskName } from '@/lib/taskName'
import { useNodeNames } from '@/composables/useNodeNames'

export interface CardWorkload {
  id: string
  type: 'swarm' | 'compose' | 'standalone'
  update?: UpdateBadgeProps
}

// This component renders the card and the dialogs it opens as siblings, so Vue has no single root
// to hand a parent's attributes to and silently drops them. The list pages address a card by
// attribute — the row id the keyboard focuses by, and the roving tabindex — so those have to be
// placed deliberately, on the card itself.
defineOptions({ inheritAttrs: false })

const props = defineProps<{
  container: Container
  stale?: boolean
  workload?: CardWorkload
}>()

const { t } = useI18n()
const router = useRouter()
const mutateWithFeedback = useMutateWithFeedback()
const { isAdmin } = useSession()

const { data: agentsData } = useQuery({
  queryKey: agentKeys.list(),
  queryFn: ({ signal }) => listAgents(signal),
})

const agentHostname = computed(() => {
  const agentId = props.container.agentId
  if (!agentId) return undefined
  return agentsData.value?.find((agent) => agent.agentId === agentId)?.hostname
})

const showRestartConfirm = ref(false)
const actionPending = ref(false)

const containerStatus = computed(() => statusOf(props.container))

function openRuntime(tab: RuntimeTab, event: Event) {
  const { containerId: targetId, name: title, imageRef: subtitle } = props.container
  openRuntimePanel({ kind: 'runtime', targetType: 'container', targetId, title, subtitle, tab }, event.currentTarget as HTMLElement)
}

// A task's name as an operator reads it: the task ID cut short, a global task's node read as its host.
const { nameOf } = useNodeNames()
const displayName = computed(() => readableTaskName(props.container.name, nameOf.value, 6))
const uptime = computed(() => (isLiveContainer(containerStatus.value) ? formatUptime(props.container.startedAt, { seconds: true, future: 'minutes' }) : NO_VALUE))

function openContainer() {
  void router.push(`/containers/${props.container.containerId}`)
}

function onCardKeydown(e: KeyboardEvent) {
  // Only the card's own keys: Enter on a footer action is that action's, refused or not.
  if (e.target !== e.currentTarget) return
  if (e.key === 'Enter' || e.key === ' ') {
    e.preventDefault()
    openContainer()
  }
}

async function handleRestart() {
  showRestartConfirm.value = false
  await mutateWithFeedback({
    run: () => restartContainer(props.container.containerId),
    pending: actionPending,
    success: () => t('toast.container.restartStarted', { name: props.container.name }),
    successOptions: { actionLabel: t('common.action.viewInActivity'), actionTo: '/activity' },
    invalidate: () => [containerKeys.detail(props.container.containerId), auditKeys.all],
    errorFallback: () => t('toast.container.restartError', { name: props.container.name }),
  })
}

const actionsDisabled = computed(() => props.stale === true || actionPending.value)
const staleTooltip = computed(() => t('containers.card.actionReason.agentOffline'))
const actionDisabledTooltip = computed(() => (
  props.stale === true ? staleTooltip.value : t('containers.card.actionReason.actionPending')
))

const driftFlags = computed(() => {
  const flags = props.container.flags ?? []
  if (props.stale && !flags.includes('agent-offline')) return [...flags, 'agent-offline']
  return flags
})

const isRunning = computed(() => containerStatus.value === 'running')

// Icons + gating sourced from the shared action def catalog (actions/actionDefs.ts) — the same
// defs the command palette's Actions group renders from.
const logsIcon = containerActions.find((def) => def.id === 'logs')!.icon
const inspectIcon = containerActions.find((def) => def.id === 'inspect')!.icon

function actionCtx(): ContainerActionCtx {
  return { isBlocked: actionsDisabled.value, isAdmin: isAdmin.value, isRunning: isRunning.value, isLive: isLiveContainer(containerStatus.value), hasEnded: hasContainerEnded(containerStatus.value), isPaused: containerStatus.value === 'paused' }
}

function actionTarget(): ContainerActionTarget {
  return { containerId: props.container.containerId, name: props.container.name }
}

// Restart dispatches to an admin-only endpoint (server.go's adminRouter group) — gating sourced
// from the shared action def so the card and the command palette never drift.
const actionGate = useActionGate(containerActions, actionTarget, actionCtx)
const {
  def: { icon: restartIcon },
  blocked: restartDisabled,
  reason: restartDisabledReason,
} = actionGate('restart', (code) => {
  if (code === 'controllerUnreachable') {
    return t('containers.card.actionReason.controllerUnreachable')
  }
  if (code === 'agentOffline') return actionDisabledTooltip.value
  if (code === 'adminOnly') return t('common.adminRequired')
  return undefined
})

const {
  def: { icon: terminalIcon },
  blocked: terminalDisabled,
  reason: terminalDisabledReason,
} = actionGate('terminal', (code) => {
  // Stated before the fall-through: the tooltip's default is "container is not running", which
  // would be a factual claim about the container while the truth is that nothing can be asked.
  if (code === 'controllerUnreachable') {
    return t('containers.card.actionReason.controllerUnreachable')
  }
  if (code === 'agentOffline') return actionDisabledTooltip.value
  if (code === 'adminOnly') return t('common.adminRequired')
  if (code === 'paused') return t('containers.card.actionReason.paused')
  return t('containers.card.actionReason.notRunning')
})
</script>

<template>
  <article
    class="ccard"
    role="button"
    tabindex="0"
    :aria-label="t('containers.card.openAriaLabel', { name: displayName })"
    v-bind="$attrs"
    @click="openContainer"
    @keydown="onCardKeydown"
  >
    <!-- Card header: instance id + uptime in subtitle; type chip on the right -->
    <div class="ccard-h">
      <div class="ccard-id">
        <div class="nm mono">
          {{ displayName }}
        </div>
        <div
          v-if="workload"
          class="sub"
        >
          {{ workload.id }} · {{ t('common.field.uptime') }} <span class="mono">{{ uptime }}</span>
        </div>
      </div>
      <TypeChip
        v-if="workload"
        :workload-type="workload.type"
      />
    </div>

    <!-- Status row: StatusBadge + drift badge when stale -->
    <div class="ccard-status">
      <StatusBadge :status="containerStatus" />
      <ConditionBadge
        v-for="flag in driftFlags"
        :key="flag"
        :type="flag"
      />
    </div>

    <!-- Fields grid: Image / Update / Node -->
    <div class="wcard-fields">
      <span class="fk">{{ t('common.field.image') }}</span>
      <span class="fv mono">{{ container.imageRef }}</span>
      <span class="fk">{{ t('common.field.update') }}</span>
      <span class="fv">
        <UpdateBadge
          v-if="workload?.update"
          v-bind="workload.update"
          :stale="stale"
        />
        <span
          v-else
          class="faint"
        >—</span>
      </span>
      <span class="fk">{{ t('common.field.node') }}</span>
      <span class="fv">
        <span
          v-if="container.nodeId || agentHostname"
          class="nodechips"
        >
          <NodeChip
            :node-id="container.nodeId ?? undefined"
            :fallback="agentHostname"
          />
        </span>
        <span
          v-else
          class="faint"
        >—</span>
      </span>
    </div>

    <!-- Action toolbar -->
    <div
      class="ccard-foot"
      role="toolbar"
      :aria-label="t('containers.card.actionsAriaLabel', { name: container.name })"
      @click.stop
    >
      <div class="qa">
        <!-- Logs -->
        <CardActionBtn
          :label="t('containers.card.action.logs')"
          :icon="logsIcon"
          :blocked="actionsDisabled"
          :reason="actionDisabledTooltip"
          @click="openRuntime('logs', $event)"
        />

        <!-- Terminal -->
        <CardActionBtn
          :label="t('containers.card.action.terminal')"
          :icon="terminalIcon"
          :blocked="terminalDisabled"
          :reason="terminalDisabledReason"
          @click="openRuntime('terminal', $event)"
        />

        <!-- Restart -->
        <CardActionBtn
          :label="t('containers.card.action.restart')"
          :icon="restartIcon"
          :blocked="restartDisabled"
          :reason="restartDisabledReason"
          @click="showRestartConfirm = true"
        />

        <!-- Inspect -->
        <CardActionBtn
          :label="t('containers.card.action.inspect')"
          :icon="inspectIcon"
          :blocked="actionsDisabled"
          :reason="actionDisabledTooltip"
          @click="openRuntime('inspect', $event)"
        />
      </div>
    </div>
  </article>

  <ContainerActionDialog
    :open="showRestartConfirm"
    action="restart"
    :container="container"
    :workload-name="workload?.type === 'swarm' ? workload.id : null"
    :node-name="agentHostname"
    @confirm="handleRestart"
    @cancel="showRestartConfirm = false"
  />
</template>

<style scoped>
.ccard {
  display: flex;
  flex-direction: column;
  gap: var(--density-cell-padding-y);
  background: var(--surface-2);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
  padding: calc(var(--density-cell-padding-y) + var(--space-0-5)) var(--space-4) var(--density-cell-padding-y);
  cursor: pointer;
  text-align: left;
  transition:
    border-color var(--dur-fast) var(--ease-out),
    background var(--dur-fast) var(--ease-out);
}

.ccard:hover {
  border-color: var(--border-default);
  background: var(--surface-1);
  box-shadow: var(--shadow-sm);
}

.ccard:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: 2px;
}

.ccard-h {
  display: flex;
  align-items: flex-start;
  gap: var(--space-2);
}

.ccard-id {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
}

.nm {
  font-weight: var(--weight-semibold);
  font-size: var(--text-sm);
  overflow-wrap: anywhere;
  line-height: 1.35;
  color: var(--fg);
}

.mono {
  font-family: var(--font-mono);
}

.sub {
  font-size: var(--text-caption);
  color: var(--fg-subtle);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ccard-status {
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
  font-family: var(--font-cond, var(--font-sans));
  font-size: var(--text-nano);
  font-weight: var(--weight-semibold);
  letter-spacing: var(--tracking-caps-tight);
  text-transform: uppercase;
  color: var(--fg-faint);
  white-space: nowrap;
}

.fv {
  font-size: var(--text-sm);
  color: var(--fg-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.fv.mono {
  font-size: var(--text-caption);
}

.faint {
  color: var(--fg-faint);
}

.nodechips {
  display: flex;
  gap: var(--space-1-5);
  flex-wrap: wrap;
}

.ccard-foot {
  display: flex;
  align-items: center;
  margin-top: auto;
  padding-top: var(--space-3);
  border-top: 1px solid var(--border-subtle);
}

.qa {
  display: flex;
  align-items: center;
  gap: var(--space-1);
}
</style>
