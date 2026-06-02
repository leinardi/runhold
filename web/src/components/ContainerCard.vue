<script setup lang="ts">
import { ref, computed } from 'vue'
import { useRouter } from 'vue-router'
import { useQueryClient } from '@tanstack/vue-query'
import { ScrollText, SquareTerminal, RotateCcw, FileJson } from '@lucide/vue'
import type { Container } from '@/api/containers'
import { inspectContainer } from '@/api/containers'
import { restartContainer } from '@/api/mutations'
import { errorMessage } from '@/api/client'
import { queryKeys } from '@/composables/useQueryKeys'
import { useToast } from '@/composables/useToast'
import StatusBadge from './StatusBadge.vue'
import TypeChip from './TypeChip.vue'
import ConfirmDangerDialog from './ConfirmDangerDialog.vue'
import InspectDrawer from './InspectDrawer.vue'
import LogsDrawer from './LogsDrawer.vue'
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip'

export interface CardWorkload {
  id: string
  type: 'swarm' | 'compose' | 'standalone'
}

const props = defineProps<{
  container: Container
  stale?: boolean
  workload?: CardWorkload
}>()

const router = useRouter()
const queryClient = useQueryClient()
const toast = useToast()

const showRestartConfirm = ref(false)
const showInspect = ref(false)
const showLogs = ref(false)
const inspectData = ref<Record<string, unknown> | null>(null)
const inspectLoading = ref(false)
const actionPending = ref(false)

type ContainerStatus = 'running' | 'failed' | 'pending' | 'paused' | 'shutdown' | 'starting' | 'restarting' | 'complete'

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
    void queryClient.invalidateQueries({ queryKey: queryKeys.container(props.container.containerId) })
    void queryClient.invalidateQueries({ queryKey: queryKeys.audit() })
  } catch (err) {
    toast.error(errorMessage(err, `Failed to restart ${props.container.name}`))
  } finally {
    actionPending.value = false
  }
}

async function openInspect() {
  showInspect.value = true
  inspectLoading.value = true
  try {
    inspectData.value = await inspectContainer(props.container.containerId)
  } catch {
    inspectData.value = null
  } finally {
    inspectLoading.value = false
  }
}

const actionsDisabled = computed(() => props.stale === true || actionPending.value)
const staleTooltip = 'Agent offline — action unavailable'
const terminalTooltip = 'Available in v0.3'
</script>

<template>
  <TooltipProvider>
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
        <span
          v-if="stale"
          class="stale-chip"
        >stale</span>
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
          <Tooltip>
            <TooltipTrigger as-child>
              <button
                class="cardact"
                aria-label="Logs"
                :disabled="actionsDisabled"
                @click.stop="showLogs = true"
              >
                <ScrollText
                  :size="16"
                  :stroke-width="1.75"
                />
              </button>
            </TooltipTrigger>
            <TooltipContent>
              {{ stale ? staleTooltip : 'Logs' }}
            </TooltipContent>
          </Tooltip>

          <!-- Terminal (v0.3) -->
          <Tooltip>
            <TooltipTrigger as-child>
              <button
                class="cardact"
                aria-label="Terminal"
                disabled
                @click.stop
              >
                <SquareTerminal
                  :size="16"
                  :stroke-width="1.75"
                />
              </button>
            </TooltipTrigger>
            <TooltipContent>{{ terminalTooltip }}</TooltipContent>
          </Tooltip>

          <!-- Restart -->
          <Tooltip>
            <TooltipTrigger as-child>
              <button
                class="cardact"
                aria-label="Restart"
                :disabled="actionsDisabled"
                @click.stop="showRestartConfirm = true"
              >
                <RotateCcw
                  :size="16"
                  :stroke-width="1.75"
                />
              </button>
            </TooltipTrigger>
            <TooltipContent>
              {{ stale ? staleTooltip : 'Restart' }}
            </TooltipContent>
          </Tooltip>

          <!-- Inspect -->
          <Tooltip>
            <TooltipTrigger as-child>
              <button
                class="cardact"
                aria-label="Inspect"
                :disabled="actionsDisabled"
                @click.stop="openInspect"
              >
                <FileJson
                  :size="16"
                  :stroke-width="1.75"
                />
              </button>
            </TooltipTrigger>
            <TooltipContent>
              {{ stale ? staleTooltip : 'Inspect' }}
            </TooltipContent>
          </Tooltip>
        </div>
      </div>
    </article>
  </TooltipProvider>

  <ConfirmDangerDialog
    :open="showRestartConfirm"
    title="Restart container"
    :description="`Restart '${container.name}'?`"
    confirm-label="Restart"
    :protected="false"
    @confirm="handleRestart"
    @cancel="showRestartConfirm = false"
  />

  <InspectDrawer
    :open="showInspect"
    :title="container.name"
    :data="inspectData"
    :loading="inspectLoading"
    @close="showInspect = false"
  />

  <LogsDrawer
    :open="showLogs"
    :container-id="container.containerId"
    :container-name="container.name"
    @close="showLogs = false"
  />
</template>

<style scoped>
.ccard {
  display: flex;
  flex-direction: column;
  gap: 12px;
  background: var(--surface-2);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
  padding: 14px 15px 12px;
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
  gap: 4px;
}

.nm {
  font-weight: 600;
  font-size: 12.5px;
  overflow-wrap: anywhere;
  line-height: 1.35;
  color: var(--fg);
}

.mono {
  font-family: var(--font-mono);
}

.sub {
  font-size: 12px;
  color: var(--fg-subtle);
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.ccard-status {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 7px;
}

.stale-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 18px;
  padding: 0 7px;
  border-radius: var(--radius-full);
  font-family: var(--font-cond, var(--font-sans));
  font-weight: 600;
  font-size: 10px;
  letter-spacing: 0.04em;
  text-transform: uppercase;
  background: var(--warn-bg);
  border: 1px solid var(--warn-border);
  color: var(--warn-fg);
}

.nodechip {
  font-family: var(--font-mono);
  font-size: 11px;
  color: var(--fg-subtle);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-xs);
  padding: 1px 6px;
}

.wcard-fields {
  display: grid;
  grid-template-columns: auto 1fr;
  gap: 3px 10px;
  align-items: baseline;
}

.fk {
  font-family: var(--font-cond, var(--font-sans));
  font-size: 10.5px;
  font-weight: 600;
  letter-spacing: 0.06em;
  text-transform: uppercase;
  color: var(--fg-faint);
  white-space: nowrap;
}

.fv {
  font-size: 11.5px;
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
  padding-top: 11px;
  border-top: 1px solid var(--border-subtle);
}

.qa {
  display: flex;
  align-items: center;
  gap: 4px;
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
