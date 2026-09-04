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
import { useQuery, useQueryClient } from '@tanstack/vue-query'
import { Button } from '@/components/ui/button'
import { containerActions, type ContainerActionCtx, type ContainerActionTarget } from '@/actions/actionDefs'
import type { Container } from '@/api/containers'
import { containerKeys } from '@/api/containers'
import { agentKeys, listAgents } from '@/api/agents'
import { auditKeys } from '@/api/audit'
import { restartContainer } from '@/api/mutations'
import { errorMessage } from '@/api/client'
import { useToast } from '@/composables/useToast'
import { useSession } from '@/composables/useSession'
import StatusBadge from './StatusBadge.vue'
import TypeChip from './TypeChip.vue'
import ConditionBadge from './ConditionBadge.vue'
import NodeChip from './NodeChip.vue'
import UpdateBadge from './UpdateBadge.vue'
import ConfirmDangerDialog from './ConfirmDangerDialog.vue'
import RuntimeDrawer from './RuntimeDrawer.vue'

export interface CardWorkload {
  id: string
  routeId?: string
  type: 'swarm' | 'compose' | 'standalone'
  updateStatus?: string
  decision?: string
  reason?: string
}

type RuntimeTab = 'logs' | 'terminal' | 'inspect'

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
const queryClient = useQueryClient()
const toast = useToast()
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
const showRuntime = ref(false)
const runtimeTab = ref<RuntimeTab>('inspect')
const actionPending = ref(false)

type ContainerStatus = 'running' | 'failed' | 'pending' | 'paused' | 'shutdown' | 'starting' | 'restarting' | 'complete'

// fallow-ignore-next-line complexity
const containerStatus = computed((): ContainerStatus => {
  const s = props.container.status.toLowerCase()
  if (s === 'running') return 'running'
  if (s === 'exited' || s === 'dead') return 'failed'
  if (s === 'paused') return 'paused'
  if (s === 'restarting') return 'restarting'
  if (s === 'created') return 'pending'
  return 'pending'
})

function formatUptime(startedAt: string | null | undefined): string {
  if (!startedAt) return '—'
  const diff = Date.now() - new Date(startedAt).getTime()
  const mins = Math.floor(diff / 60_000)
  const hours = Math.floor(diff / 3_600_000)
  const days = Math.floor(diff / 86_400_000)
  if (days > 0) return `${days}d`
  if (hours > 0) return `${hours}h`
  return `${mins}m`
}

// Shorten Swarm-task names: "service.slot.taskid25charhash" → "service.slot.taskid6"
const TASK_NAME_RE = /^(.+)\.(\d+)\.([a-z0-9]+)$/

function shortContainerName(name: string): string {
  const m = TASK_NAME_RE.exec(name)
  if (m) return `${m[1]}.${m[2]}.${m[3].slice(0, 6)}`
  return name
}

const displayName = computed(() => shortContainerName(props.container.name))
const uptime = computed(() => formatUptime(props.container.startedAt))

function navigateToWorkload() {
  // Swarm only, for now. `id` is a display label ("media/web") and pushing it produced a URL that
  // matched no route; the encoded Compose id does address a real workload, but the detail page is
  // still typed on services and would render an empty shell while polling a 404. Until it handles
  // Compose (4.5), opening the container itself is the honest destination.
  if (props.workload?.type === 'swarm' && props.workload.routeId) {
    void router.push(`/workloads/${props.workload.routeId}`)
  } else {
    void router.push(`/containers/${props.container.containerId}`)
  }
}

function onCardKeydown(e: KeyboardEvent) {
  if (e.key === 'Enter' || e.key === ' ') {
    e.preventDefault()
    navigateToWorkload()
  }
}

async function handleRestart() {
  showRestartConfirm.value = false
  actionPending.value = true
  try {
    await restartContainer(props.container.containerId)
    toast.success(t('toast.container.restartStarted', { name: props.container.name }), {
      actionLabel: t('common.action.viewInActivity'),
      actionTo: '/activity',
    })
    void queryClient.invalidateQueries({ queryKey: containerKeys.detail(props.container.containerId) })
    void queryClient.invalidateQueries({ queryKey: auditKeys.all })
  } catch (err) {
    toast.error(errorMessage(err, t('toast.container.restartError', { name: props.container.name })))
  } finally {
    actionPending.value = false
  }
}

function openRuntime(tab: RuntimeTab) {
  runtimeTab.value = tab
  showRuntime.value = true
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
  return { isBlocked: actionsDisabled.value, isAdmin: isAdmin.value, isRunning: isRunning.value }
}

function actionTarget(): ContainerActionTarget {
  return { containerId: props.container.containerId, name: props.container.name }
}

// Restart dispatches to an admin-only endpoint (server.go's adminRouter group) — gating sourced
// from the shared action def so the card and the command palette never drift.
const restartActionDef = containerActions.find((def) => def.id === 'restart')!
const restartIcon = restartActionDef.icon
const restartReasonCode = computed(() => restartActionDef.blockedReason(actionTarget(), actionCtx()))
const restartDisabled = computed(() => !!restartReasonCode.value)
const restartDisabledReason = computed(() => {
  if (restartReasonCode.value === 'controllerUnreachable') {
    return t('containers.card.actionReason.controllerUnreachable')
  }
  if (restartReasonCode.value === 'agentOffline') return actionDisabledTooltip.value
  if (restartReasonCode.value === 'adminOnly') return t('containers.card.actionReason.adminOnlyAction')
  return undefined
})

const terminalActionDef = containerActions.find((def) => def.id === 'terminal')!
const terminalIcon = terminalActionDef.icon
const terminalReasonCode = computed(() => terminalActionDef.blockedReason(actionTarget(), actionCtx()))
const terminalDisabled = computed(() => !!terminalReasonCode.value)
const terminalDisabledReason = computed(() => {
  // Stated before the fall-through: the tooltip's default is "container is not running", which
  // would be a factual claim about the container while the truth is that nothing can be asked.
  if (terminalReasonCode.value === 'controllerUnreachable') {
    return t('containers.card.actionReason.controllerUnreachable')
  }
  if (terminalReasonCode.value === 'agentOffline') return actionDisabledTooltip.value
  if (terminalReasonCode.value === 'adminOnly') return t('containers.card.actionReason.adminOnly')
  return t('containers.card.actionReason.notRunning')
})
</script>

<template>
  <article
    class="ccard"
    role="button"
    tabindex="0"
    :aria-label="t('containers.card.openAriaLabel', { name: workload?.id ?? container.name })"
    v-bind="$attrs"
    @click="navigateToWorkload"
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
          {{ workload.id }} <span aria-hidden="true">·</span> {{ t('common.field.uptime') }} <span class="mono">{{ uptime }}</span>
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
          v-if="workload?.updateStatus"
          :update-status="workload.updateStatus"
          :decision="workload.decision"
          :reason="workload.reason"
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
        <span
          v-if="actionsDisabled"
          :title="actionDisabledTooltip"
        >
          <Button
            variant="card-action"
            disabled
            :aria-label="t('containers.card.action.logs')"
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
          :aria-label="t('containers.card.action.logs')"
          :title="t('containers.card.action.logs')"
          @click.stop="openRuntime('logs')"
        >
          <component
            :is="logsIcon"
            :size="16"
          />
        </Button>

        <!-- Terminal -->
        <span
          v-if="terminalDisabled"
          :title="terminalDisabledReason"
        >
          <Button
            variant="card-action"
            disabled
            :aria-label="t('containers.card.action.terminal')"
          >
            <component
              :is="terminalIcon"
              :size="16"
            />
          </Button>
        </span>
        <Button
          v-else
          variant="card-action"
          :aria-label="t('containers.card.action.terminal')"
          :title="t('containers.card.action.terminal')"
          @click.stop="openRuntime('terminal')"
        >
          <component
            :is="terminalIcon"
            :size="16"
          />
        </Button>

        <!-- Restart -->
        <span
          v-if="restartDisabled"
          :title="restartDisabledReason"
        >
          <Button
            variant="card-action"
            disabled
            :aria-label="t('containers.card.action.restart')"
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
          :aria-label="t('containers.card.action.restart')"
          :title="t('containers.card.action.restart')"
          @click.stop="showRestartConfirm = true"
        >
          <component
            :is="restartIcon"
            :size="16"
          />
        </Button>

        <!-- Inspect -->
        <span
          v-if="actionsDisabled"
          :title="actionDisabledTooltip"
        >
          <Button
            variant="card-action"
            disabled
            :aria-label="t('containers.card.action.inspect')"
          >
            <component
              :is="inspectIcon"
              :size="16"
            />
          </Button>
        </span>
        <Button
          v-else
          variant="card-action"
          :aria-label="t('containers.card.action.inspect')"
          :title="t('containers.card.action.inspect')"
          @click.stop="openRuntime('inspect')"
        >
          <component
            :is="inspectIcon"
            :size="16"
          />
        </Button>
      </div>
    </div>
  </article>

  <ConfirmDangerDialog
    :open="showRestartConfirm"
    title="Restart container"
    :description="`Restart '${container.name}'?`"
    confirm-label="Restart"
    :protected="false"
    :what-will-happen="[
      { kind: 'warning', text: t('dialogs.confirm.whatWillHappen.containerStop.processStopped') },
      { kind: 'info', text: t('dialogs.confirm.whatWillHappen.serviceRemove.auditRecorded') },
    ]"
    @confirm="handleRestart"
    @cancel="showRestartConfirm = false"
  />

  <RuntimeDrawer
    :open="showRuntime"
    target-type="container"
    :target-id="container.containerId"
    :title="container.name"
    :subtitle="container.imageRef"
    :initial-tab="runtimeTab"
    @close="showRuntime = false"
  />
</template>

<style scoped>
.ccard {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
  background: var(--surface-2);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
  padding: var(--space-3-5) var(--space-4) var(--space-3);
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
  font-size: var(--text-caption);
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
  gap: var(--space-0-5) var(--space-2-5);
  align-items: baseline;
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
  font-size: var(--text-caption);
  color: var(--fg-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.fv.mono {
  font-family: var(--font-mono);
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
  padding-top: var(--space-2-5);
  border-top: 1px solid var(--border-subtle);
}

.qa {
  display: flex;
  align-items: center;
  gap: var(--space-1);
}
</style>
