<script setup lang="ts">
import { ref, computed } from 'vue'
import { useRouter } from 'vue-router'
import { useQueryClient } from '@tanstack/vue-query'
import { ScrollText, SquareTerminal, RotateCcw, FileJson } from '@lucide/vue'
import type { Container } from '@/api/containers'
import { containerKeys } from '@/api/containers'
import { auditKeys } from '@/api/audit'
import { restartContainer } from '@/api/mutations'
import { errorMessage } from '@/api/client'
import { useToast } from '@/composables/useToast'
import StatusBadge from './StatusBadge.vue'
import TypeChip from './TypeChip.vue'
import StaleMarker from './StaleMarker.vue'
import ConfirmDangerDialog from './ConfirmDangerDialog.vue'
import RuntimeDrawer from './RuntimeDrawer.vue'

export interface CardWorkload {
  id: string
  type: 'swarm' | 'compose' | 'standalone'
}

type RuntimeTab = 'logs' | 'terminal' | 'inspect'

const props = defineProps<{
  container: Container
  stale?: boolean
  workload?: CardWorkload
}>()

const router = useRouter()
const queryClient = useQueryClient()
const toast = useToast()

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

function navigateToWorkload() {
  if (props.workload && props.workload.type !== 'standalone') {
    void router.push(`/workloads/${props.workload.id}`)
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
    toast.success(`Restarting ${props.container.name}`, {
      actionLabel: 'View in activity',
      actionTo: '/activity',
    })
    void queryClient.invalidateQueries({ queryKey: containerKeys.detail(props.container.containerId) })
    void queryClient.invalidateQueries({ queryKey: auditKeys.all })
  } catch (err) {
    toast.error(errorMessage(err, `Failed to restart ${props.container.name}`))
  } finally {
    actionPending.value = false
  }
}

function openRuntime(tab: RuntimeTab) {
  runtimeTab.value = tab
  showRuntime.value = true
}

const actionsDisabled = computed(() => props.stale === true || actionPending.value)
const staleTooltip = 'Agent offline — action unavailable'
const actionDisabledTooltip = computed(() => (props.stale === true ? staleTooltip : 'Action pending'))
const terminalTooltip = 'Terminal arrives in v0.3'
</script>

<template>
  <article
    class="ccard"
    role="button"
    tabindex="0"
    :aria-label="`Open ${workload?.id ?? container.name}`"
    @click="navigateToWorkload"
    @keydown="onCardKeydown"
  >
    <!-- Card header: instance id + workload / type chip -->
    <div class="ccard-h">
      <div class="ccard-id">
        <div class="nm mono">
          {{ displayName }}
        </div>
        <div
          v-if="workload"
          class="sub"
        >
          {{ workload.id }}
          <span aria-hidden="true">·</span>
          <TypeChip :workload-type="workload.type" />
        </div>
      </div>
    </div>

    <!-- Status row: StatusBadge + stale chip + node chip -->
    <div class="ccard-status">
      <StatusBadge :status="containerStatus" />
      <StaleMarker
        v-if="stale"
        stale
        :last-seen-at="undefined"
      />
      <span
        v-if="container.nodeId"
        class="nodechip"
      >{{ container.nodeId.slice(0, 12) }}</span>
    </div>

    <!-- Fields grid: Image / Uptime -->
    <div class="wcard-fields">
      <span class="fk">Image</span>
      <span class="fv mono">{{ container.imageRef }}</span>
      <span class="fk">Uptime</span>
      <span class="fv mono">{{ formatUptime(container.startedAt) }}</span>
    </div>

    <!-- Action toolbar -->
    <div
      class="ccard-foot"
      role="toolbar"
      :aria-label="`Actions for ${container.name}`"
      @click.stop
    >
      <div class="qa">
        <!-- Logs -->
        <span
          v-if="actionsDisabled"
          :title="actionDisabledTooltip"
        >
          <button
            class="cardact"
            disabled
            aria-label="Logs"
          >
            <ScrollText
              :size="16"
              :stroke-width="1.75"
            />
          </button>
        </span>
        <button
          v-else
          class="cardact"
          aria-label="Logs"
          title="Logs"
          @click.stop="openRuntime('logs')"
        >
          <ScrollText
            :size="16"
            :stroke-width="1.75"
          />
        </button>

        <!-- Terminal (v0.3) -->
        <span
          v-if="actionsDisabled"
          :title="actionDisabledTooltip"
        >
          <button
            class="cardact"
            disabled
            aria-label="Terminal"
          >
            <SquareTerminal
              :size="16"
              :stroke-width="1.75"
            />
          </button>
        </span>
        <button
          v-else
          class="cardact"
          aria-label="Terminal"
          :title="terminalTooltip"
          @click.stop="openRuntime('terminal')"
        >
          <SquareTerminal
            :size="16"
            :stroke-width="1.75"
          />
        </button>

        <!-- Restart -->
        <span
          v-if="actionsDisabled"
          :title="actionDisabledTooltip"
        >
          <button
            class="cardact"
            disabled
            aria-label="Restart"
          >
            <RotateCcw
              :size="16"
              :stroke-width="1.75"
            />
          </button>
        </span>
        <button
          v-else
          class="cardact"
          aria-label="Restart"
          title="Restart"
          @click.stop="showRestartConfirm = true"
        >
          <RotateCcw
            :size="16"
            :stroke-width="1.75"
          />
        </button>

        <!-- Inspect -->
        <span
          v-if="actionsDisabled"
          :title="actionDisabledTooltip"
        >
          <button
            class="cardact"
            disabled
            aria-label="Inspect"
          >
            <FileJson
              :size="16"
              :stroke-width="1.75"
            />
          </button>
        </span>
        <button
          v-else
          class="cardact"
          aria-label="Inspect"
          title="Inspect"
          @click.stop="openRuntime('inspect')"
        >
          <FileJson
            :size="16"
            :stroke-width="1.75"
          />
        </button>
      </div>
    </div>
  </article>

  <ConfirmDangerDialog
    :open="showRestartConfirm"
    title="Restart container"
    :description="`Restart '${container.name}'?`"
    confirm-label="Restart"
    :protected="false"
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

.ccard-id {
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
  display: flex;
  align-items: center;
  gap: var(--space-1-5);
  flex-wrap: wrap;
}

.ccard-status {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-2);
}

.nodechip {
  font-family: var(--font-mono);
  font-size: var(--text-micro);
  color: var(--fg-subtle);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-xs);
  padding: 1px var(--space-1-5);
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

.cardact {
  width: 36px;
  height: 36px;
  flex: none;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--surface-1);
  color: var(--fg-subtle);
  cursor: pointer;
  transition:
    background var(--dur-fast) var(--ease-out),
    color var(--dur-fast) var(--ease-out),
    border-color var(--dur-fast) var(--ease-out);
}

.cardact:hover:not(:disabled) {
  background: var(--surface-3);
  color: var(--fg);
  border-color: var(--border-default);
}

.cardact:disabled {
  opacity: 0.4;
  pointer-events: none;
}
</style>
