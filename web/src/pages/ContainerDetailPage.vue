<script setup lang="ts">
import { ref, computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useQuery, useQueryClient } from '@tanstack/vue-query'
import {
  ChevronLeft,
  RotateCcw,
  SquareTerminal,
  Square,
  Trash2,
  FileJson,
  ScrollText,
  Activity,
  Box,
} from '@lucide/vue'
import { TooltipProvider, Tooltip, TooltipTrigger, TooltipContent } from '@/components/ui/tooltip'
import { Button } from '@/components/ui/button'
import { queryKeys } from '@/composables/useQueryKeys'
import { getContainer } from '@/api/containers'
import { listAuditEvents } from '@/api/audit'
import { restartContainer, stopContainer, deleteContainer } from '@/api/mutations'
import { errorMessage } from '@/api/client'
import { useToast } from '@/composables/useToast'
import StatusBadge from '@/components/StatusBadge.vue'
import NodeChip from '@/components/NodeChip.vue'
import ActivityRow from '@/components/ActivityRow.vue'
import ConfirmDangerDialog from '@/components/ConfirmDangerDialog.vue'
import RuntimeDrawer from '@/components/RuntimeDrawer.vue'

const route = useRoute()
const router = useRouter()
const queryClient = useQueryClient()
const toast = useToast()

type RuntimeTab = 'logs' | 'terminal' | 'inspect'

const containerId = computed(() => route.params['containerId'] as string)
const showStopConfirm = ref(false)
const showRemoveConfirm = ref(false)
const showRuntime = ref(false)
const runtimeTab = ref<RuntimeTab>('inspect')
const actionPending = ref(false)

const { data: container, isPending } = useQuery({
  queryKey: computed(() => queryKeys.container(containerId.value)),
  queryFn: () => getContainer(containerId.value),
})

const { data: auditData } = useQuery({
  queryKey: computed(() => queryKeys.audit({ targetId: containerId.value, limit: 10 })),
  queryFn: () => listAuditEvents({ targetId: containerId.value, limit: 10 }),
})

const isProtected = computed(() => container.value?.labels?.['driftlock.protect'] === 'true')
const auditEvents = computed(() => auditData.value?.events ?? [])

type ContainerStatus = 'running' | 'failed' | 'pending' | 'paused' | 'shutdown' | 'starting' | 'restarting' | 'complete'

function toStatus(s: string | undefined): ContainerStatus {
  const valid: ContainerStatus[] = ['running', 'failed', 'pending', 'paused', 'shutdown', 'starting', 'restarting', 'complete']
  return valid.includes(s as ContainerStatus) ? (s as ContainerStatus) : 'pending'
}

function fmtDate(dateStr: string | null | undefined): string {
  if (!dateStr) return '—'
  return new Date(dateStr).toLocaleString()
}

function fmtEventTime(dateStr: string): string {
  return new Date(dateStr).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
}

function eventKind(result: string): string {
  if (result === 'success') return 'ok'
  if (result === 'failure') return 'danger'
  return 'warn'
}

async function handleRestart() {
  actionPending.value = true
  try {
    await restartContainer(containerId.value)
    toast.success(`Restarting ${container.value?.name ?? containerId.value}`, {
      actionLabel: 'View in activity',
      actionTo: '/activity',
    })
    void queryClient.invalidateQueries({ queryKey: queryKeys.container(containerId.value) })
  } catch (err) {
    toast.error(errorMessage(err, 'Failed to restart container'))
  } finally {
    actionPending.value = false
  }
}

async function handleStop() {
  showStopConfirm.value = false
  actionPending.value = true
  try {
    await stopContainer(containerId.value)
    toast.success(`Stopped ${container.value?.name ?? containerId.value}`)
    void queryClient.invalidateQueries({ queryKey: queryKeys.container(containerId.value) })
  } catch (err) {
    toast.error(errorMessage(err, 'Failed to stop container'))
  } finally {
    actionPending.value = false
  }
}

async function handleRemove() {
  showRemoveConfirm.value = false
  actionPending.value = true
  try {
    await deleteContainer(containerId.value)
    toast.success(`Removed ${container.value?.name ?? containerId.value}`)
    void queryClient.invalidateQueries({ queryKey: queryKeys.containers() })
    await router.push('/containers')
  } catch (err) {
    toast.error(errorMessage(err, 'Failed to remove container'))
  } finally {
    actionPending.value = false
  }
}

function openRuntime(tab: RuntimeTab) {
  runtimeTab.value = tab
  showRuntime.value = true
}
</script>

<template>
  <TooltipProvider :delay-duration="300">
    <div class="detail">
      <button
        class="back-btn"
        @click="router.push('/containers')"
      >
        <ChevronLeft
          :size="15"
          :stroke-width="1.75"
        />
        Containers
      </button>

      <template v-if="isPending">
        <div class="title-skel" />
      </template>
      <template v-else-if="container">
        <!-- page-head -->
        <div class="page-head">
          <div>
            <h1 class="detail-title">
              <Box
                :size="20"
                :stroke-width="1.75"
                style="color: var(--fg-subtle)"
              />
              {{ container.name }}
            </h1>
            <div class="substatus">
              <StatusBadge :status="toStatus(container.status)" />
              <span class="faint">·</span>
              <span class="mono img-ref">{{ container.imageRef }}</span>
              <NodeChip
                v-if="container.nodeId"
                :node-id="container.nodeId"
              />
            </div>
          </div>

          <!-- Action bar -->
          <div
            class="actions"
            role="toolbar"
            :aria-label="`Actions for ${container.name}`"
          >
            <Tooltip>
              <TooltipTrigger as-child>
                <Button
                  variant="secondary"
                  size="sm"
                  class="act-btn"
                  aria-label="Logs"
                  @click="openRuntime('logs')"
                >
                  <ScrollText :size="15" />Logs
                </Button>
              </TooltipTrigger>
              <TooltipContent>Better Logs arrive in v0.3</TooltipContent>
            </Tooltip>

            <Tooltip>
              <TooltipTrigger as-child>
                <Button
                  variant="secondary"
                  size="sm"
                  class="act-btn"
                  aria-label="Terminal"
                  @click="openRuntime('terminal')"
                >
                  <SquareTerminal :size="15" />Terminal
                </Button>
              </TooltipTrigger>
              <TooltipContent>Terminal arrives in v0.3</TooltipContent>
            </Tooltip>

            <Button
              variant="secondary"
              size="sm"
              class="act-btn"
              :disabled="actionPending"
              @click="handleRestart"
            >
              <RotateCcw :size="15" />Restart
            </Button>

            <Button
              variant="secondary"
              size="sm"
              class="act-btn"
              :disabled="actionPending"
              @click="showStopConfirm = true"
            >
              <Square :size="15" />Stop
            </Button>

            <Button
              variant="secondary"
              size="sm"
              class="act-btn"
              @click="openRuntime('inspect')"
            >
              <FileJson :size="15" />Inspect
            </Button>

            <Button
              variant="secondary"
              size="sm"
              class="act-btn act-btn--danger"
              :disabled="actionPending || isProtected"
              @click="showRemoveConfirm = true"
            >
              <Trash2 :size="15" />Remove
            </Button>
          </div>
        </div>

        <!-- detail-grid -->
        <div class="detail-grid">
          <!-- Left: timeline -->
          <div class="card">
            <div class="card-h">
              <span class="ico">
                <Activity
                  :size="16"
                  :stroke-width="1.75"
                />
              </span>
              <span class="t">Recent activity</span>
            </div>
            <div
              class="card-b"
              style="padding-top: 6px; padding-bottom: 6px"
            >
              <div
                v-if="auditEvents.length"
                class="timeline"
              >
                <div
                  v-for="event in auditEvents"
                  :key="event.operationId"
                  class="tl-row"
                  :class="eventKind(event.result)"
                >
                  <span class="tm">{{ fmtEventTime(event.startedAt) }}</span>
                  <span class="dot" />
                  <span class="tx">{{ event.action }}</span>
                </div>
              </div>
              <ActivityRow
                v-for="event in auditEvents"
                v-else
                :key="event.operationId"
                :event="event"
              />
              <p
                v-if="!auditEvents.length"
                class="subtle card-note"
              >
                No activity recorded for this container.
              </p>
            </div>
          </div>

          <!-- Right: details -->
          <div class="right-col">
            <div class="card">
              <div class="card-h">
                <span class="ico">
                  <Box
                    :size="16"
                    :stroke-width="1.75"
                  />
                </span>
                <span class="t">Container details</span>
              </div>
              <div class="card-b">
                <div class="kv">
                  <span class="k">Status</span>
                  <span class="v">
                    <StatusBadge :status="toStatus(container.status)" />
                  </span>
                  <span class="k">Image</span>
                  <span class="v mono">{{ container.imageRef }}</span>
                  <span class="k">Node</span>
                  <span class="v">
                    <NodeChip
                      v-if="container.nodeId"
                      :node-id="container.nodeId"
                    />
                    <span
                      v-else
                      class="faint"
                    >—</span>
                  </span>
                  <span class="k">Restarts</span>
                  <span class="v mono">{{ container.restartCount }}</span>
                  <span class="k">Health</span>
                  <span class="v">{{ container.healthStatus ?? '—' }}</span>
                  <span class="k">Service</span>
                  <span class="v mono">{{ container.serviceId?.slice(0, 12) ?? '—' }}</span>
                  <span class="k">Stack</span>
                  <span class="v mono">{{ container.composeProject ?? '—' }}</span>
                  <span class="k">Created</span>
                  <span class="v">{{ fmtDate(container.createdAt) }}</span>
                  <span class="k">Started</span>
                  <span class="v">{{ fmtDate(container.startedAt) }}</span>
                </div>
              </div>
            </div>
          </div>
        </div>
      </template>
    </div>

    <ConfirmDangerDialog
      :open="showStopConfirm"
      title="Stop container"
      :description="`Stop container ${container?.name}? The container will be stopped but not removed.`"
      confirm-label="Stop"
      :protected="false"
      @confirm="handleStop"
      @cancel="showStopConfirm = false"
    />

    <ConfirmDangerDialog
      :open="showRemoveConfirm"
      title="Remove container"
      :description="`Remove container ${container?.name}? This cannot be undone.`"
      confirm-label="Remove"
      :protected="isProtected"
      @confirm="handleRemove"
      @cancel="showRemoveConfirm = false"
    />

    <RuntimeDrawer
      v-if="container"
      :open="showRuntime"
      target-type="container"
      :target-id="container.containerId"
      :title="container.name"
      :subtitle="container.imageRef"
      :initial-tab="runtimeTab"
      @close="showRuntime = false"
    />
  </TooltipProvider>
</template>

<style scoped>
.detail {
  display: flex;
  flex-direction: column;
  gap: 20px;
}

.back-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 13px;
  color: var(--fg-muted);
  background: none;
  border: none;
  padding: 0;
  cursor: pointer;
}

.back-btn:hover { color: var(--fg); }

.title-skel {
  height: 32px;
  width: 240px;
  background: var(--surface-3);
  border-radius: var(--radius-md);
}

.page-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: var(--space-4);
  flex-wrap: wrap;
  line-height: normal;
}

.detail-title {
  font-size: var(--text-3xl);
  font-weight: var(--weight-semibold);
  color: var(--fg);
  margin: 0;
  letter-spacing: -0.01em;
  display: flex;
  align-items: center;
  gap: var(--space-2-5);
}

.substatus {
  display: flex;
  align-items: center;
  gap: var(--space-2-5);
  flex-wrap: wrap;
  margin-top: 0;
  font-size: var(--text-sm);
  color: var(--fg-muted);
}

.img-ref {
  font-family: var(--font-mono);
  font-size: var(--text-caption);
  max-width: 260px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.faint { color: var(--fg-faint); }
.mono { font-family: var(--font-mono); }
.subtle { color: var(--fg-subtle); }

.actions {
  display: flex;
  align-items: center;
  gap: var(--space-1-5);
  flex-wrap: wrap;
  flex-shrink: 0;
}

.act-btn {
  height: 30px !important;
  padding: 0 var(--space-3) !important;
  font-size: var(--text-sm) !important;
  display: inline-flex !important;
  align-items: center !important;
  gap: var(--space-1-5) !important;
}

.act-btn--danger:hover:not(:disabled) {
  background: var(--danger-bg) !important;
  border-color: var(--danger-border) !important;
  color: var(--danger-fg) !important;
}

.detail-grid {
  display: grid;
  grid-template-columns: 1fr 320px;
  gap: var(--space-4);
  align-items: start;
}

@media (max-width: 1024px) {
  .detail-grid { grid-template-columns: 1fr; }
}

.right-col {
  display: flex;
  flex-direction: column;
  gap: var(--space-4);
}

.card {
  background: var(--surface-2);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
  overflow: hidden;
}

.card-h {
  display: flex;
  align-items: center;
  gap: var(--space-2-5);
  padding: var(--space-3) var(--space-4);
  border-bottom: 1px solid var(--border-subtle);
}

.card-h .t { font-size: var(--text-sm); font-weight: var(--weight-semibold); }
.card-h .ico { color: var(--fg-subtle); }

.card-b { padding: var(--space-4); }

.card-note {
  font-size: var(--text-sm);
  padding: var(--space-2) 0;
}

.timeline { display: flex; flex-direction: column; }

.tl-row {
  display: flex;
  gap: var(--space-3);
  padding: var(--space-2-5) 0;
  border-bottom: 1px solid var(--border-subtle);
}

.tl-row:last-child { border-bottom: none; }

.tl-row .tm {
  font-family: var(--font-mono);
  font-size: var(--text-caption);
  color: var(--fg-faint);
  width: 64px;
  flex: none;
}

.tl-row .dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  margin-top: var(--space-1);
  flex: none;
  background: var(--fg-faint);
}

.tl-row.ok .dot { background: var(--ok); }
.tl-row.info .dot { background: var(--info); }
.tl-row.warn .dot { background: var(--warn); }
.tl-row.danger .dot { background: var(--danger); }

.tl-row .tx { font-size: var(--text-sm); color: var(--fg); }

.kv {
  display: grid;
  grid-template-columns: auto 1fr;
  gap: var(--space-2-5) var(--space-4);
  align-items: center;
}

.kv .k {
  font-family: var(--font-cond);
  font-size: var(--text-nano);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  color: var(--fg-faint);
}

.kv .v {
  font-size: var(--text-sm);
  color: var(--fg);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.kv .v.mono {
  font-family: var(--font-mono);
  font-size: var(--text-caption);
}
</style>
