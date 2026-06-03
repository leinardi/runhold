<script setup lang="ts">
import { ref, computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useQuery, useQueryClient } from '@tanstack/vue-query'
import {
  ChevronLeft,
  ScrollText,
  SquareTerminal,
  RotateCcw,
  RefreshCw,
  FileJson,
  Trash2,
  Copy,
  Layers,
  Activity,
  WifiOff,
} from '@lucide/vue'
import { queryKeys } from '@/composables/useQueryKeys'
import { getService, inspectService } from '@/api/services'
import { listTasks } from '@/api/tasks'
import { listAuditEvents } from '@/api/audit'
import { restartService, deleteService } from '@/api/mutations'
import { errorMessage } from '@/api/client'
import { useToast } from '@/composables/useToast'
import { TooltipProvider, Tooltip, TooltipTrigger, TooltipContent } from '@/components/ui/tooltip'
import { Button } from '@/components/ui/button'
import StatusBadge from '@/components/StatusBadge.vue'
import UpdateBadge from '@/components/UpdateBadge.vue'
import TypeChip from '@/components/TypeChip.vue'
import NodeChip from '@/components/NodeChip.vue'
import StaleMarker from '@/components/StaleMarker.vue'
import ConfirmDangerDialog from '@/components/ConfirmDangerDialog.vue'
import InspectDrawer from '@/components/InspectDrawer.vue'
import DropdownMenu from '@/components/ui/dropdown-menu/DropdownMenu.vue'
import DropdownMenuTrigger from '@/components/ui/dropdown-menu/DropdownMenuTrigger.vue'
import DropdownMenuContent from '@/components/ui/dropdown-menu/DropdownMenuContent.vue'
import DropdownMenuItem from '@/components/ui/dropdown-menu/DropdownMenuItem.vue'
import DropdownMenuSeparator from '@/components/ui/dropdown-menu/DropdownMenuSeparator.vue'

const route = useRoute()
const router = useRouter()
const queryClient = useQueryClient()
const toast = useToast()
const serviceId = computed(() => route.params['workloadId'] as string)

const activeTab = ref<'instances' | 'history'>('instances')
const showRemoveConfirm = ref(false)
const showInspect = ref(false)
const inspectData = ref<Record<string, unknown> | null>(null)
const inspectLoading = ref(false)
const actionPending = ref(false)

const { data: service, isPending: servicePending } = useQuery({
  queryKey: computed(() => queryKeys.service(serviceId.value)),
  queryFn: () => getService(serviceId.value),
})

const { data: tasksData } = useQuery({
  queryKey: computed(() => queryKeys.tasks({ serviceId: serviceId.value })),
  queryFn: () => listTasks({ serviceId: serviceId.value, limit: 50 }),
})

const { data: auditData } = useQuery({
  queryKey: computed(() => queryKeys.audit({ targetId: serviceId.value, limit: 20 })),
  queryFn: () => listAuditEvents({ targetId: serviceId.value, limit: 20 }),
})

const isProtected = computed(() => service.value?.labels?.['driftlock.protect'] === 'true')

const serviceStatus = computed(() => {
  if (!service.value) return 'pending' as const
  const r = service.value.replicasRunning ?? 0
  const d = service.value.replicasDesired ?? 0
  if (d === 0) return 'paused' as const
  if (r === d) return 'running' as const
  if (r === 0) return 'failed' as const
  return 'pending' as const
})

const replicaText = computed(() => {
  const r = service.value?.replicasRunning ?? 0
  const d = service.value?.replicasDesired ?? 0
  return `${r}/${d}`
})

const tasks = computed(() => tasksData.value?.items ?? [])
const auditEvents = computed(() => auditData.value?.events ?? [])

type TaskState = 'running' | 'failed' | 'pending' | 'paused' | 'shutdown' | 'starting' | 'restarting' | 'complete'
const VALID_TASK_STATES: TaskState[] = ['running', 'failed', 'pending', 'paused', 'shutdown', 'starting', 'restarting', 'complete']

function toTaskState(s: string): TaskState {
  return VALID_TASK_STATES.includes(s as TaskState) ? (s as TaskState) : 'pending'
}

function fmtDigest(d: string | null | undefined): string {
  if (!d || d === '—') return '—'
  let s = String(d)
  if (!s.startsWith('sha256:')) s = 'sha256:' + s
  const hex = s.slice(7)
  if (hex.includes('…')) return s
  if (hex.length <= 13) return s
  return 'sha256:' + hex.slice(0, 9) + '…' + hex.slice(-4)
}

function fmtUptime(startedAt: string | null | undefined): string {
  if (!startedAt) return '—'
  const ms = Date.now() - new Date(startedAt).getTime()
  if (ms < 0) return '—'
  const s = Math.floor(ms / 1000)
  if (s < 60) return `${s}s`
  const m = Math.floor(s / 60)
  if (m < 60) return `${m}m`
  const h = Math.floor(m / 60)
  if (h < 24) return `${h}h`
  return `${Math.floor(h / 24)}d`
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
    await restartService(serviceId.value)
    toast.success(`Restarting ${service.value?.name ?? serviceId.value}`, {
      actionLabel: 'View in activity',
      actionTo: '/activity',
    })
    void queryClient.invalidateQueries({ queryKey: queryKeys.service(serviceId.value) })
    void queryClient.invalidateQueries({ queryKey: queryKeys.audit() })
  } catch (err) {
    toast.error(errorMessage(err, 'Failed to restart service'))
  } finally {
    actionPending.value = false
  }
}

async function handleRemove() {
  showRemoveConfirm.value = false
  actionPending.value = true
  try {
    await deleteService(serviceId.value)
    toast.success(`Removed ${service.value?.name ?? serviceId.value}`)
    void queryClient.invalidateQueries({ queryKey: queryKeys.services() })
    await router.push('/workloads')
  } catch (err) {
    toast.error(errorMessage(err, 'Failed to remove service'))
  } finally {
    actionPending.value = false
  }
}

async function handleInspect() {
  showInspect.value = true
  inspectLoading.value = true
  try {
    inspectData.value = await inspectService(serviceId.value)
  } catch {
    inspectData.value = null
  } finally {
    inspectLoading.value = false
  }
}

async function handleCopyId() {
  await navigator.clipboard.writeText(serviceId.value)
  toast.success('Workload ID copied')
}

const terminalTooltip = 'Available in v0.3'
</script>

<template>
  <TooltipProvider :delay-duration="300">
    <div class="detail">
      <!-- Page head -->
      <div class="page-head">
        <div>
          <button
            class="btn ghost sm back-btn"
            @click="router.push('/workloads')"
          >
            <ChevronLeft
              :size="15"
              :stroke-width="1.75"
            />
            Workloads
          </button>

          <template v-if="servicePending">
            <div class="title-skel" />
          </template>
          <template v-else-if="service">
            <h1 class="detail-title">
              {{ service.name }}
              <TypeChip
                workload-type="swarm"
                size="lg"
              />
            </h1>
            <div class="wl-substatus">
              <StatusBadge :status="serviceStatus" />
              <span class="faint">·</span>
              <span class="mono">{{ replicaText }}</span>
              <span class="faint">·</span>
              <span class="mono img-ref">{{ service.imageRef }}</span>
              <UpdateBadge :update-status="service.updateState ?? undefined" />
              <StaleMarker :last-seen-at="undefined" />
            </div>
          </template>
        </div>

        <!-- Action bar -->
        <div
          v-if="service"
          class="actions"
          role="toolbar"
          :aria-label="`Actions for ${service.name}`"
        >
          <!-- Logs -->
          <Tooltip>
            <TooltipTrigger as-child>
              <Button
                variant="secondary"
                size="sm"
                class="act-btn"
                aria-label="Logs"
              >
                <ScrollText :size="15" />
                Logs
              </Button>
            </TooltipTrigger>
            <TooltipContent>Logs</TooltipContent>
          </Tooltip>

          <!-- Terminal -->
          <Tooltip>
            <TooltipTrigger as-child>
              <Button
                variant="secondary"
                size="sm"
                class="act-btn"
                disabled
                aria-label="Terminal"
              >
                <SquareTerminal :size="15" />
                Terminal
              </Button>
            </TooltipTrigger>
            <TooltipContent>{{ terminalTooltip }}</TooltipContent>
          </Tooltip>

          <!-- Restart -->
          <Tooltip>
            <TooltipTrigger as-child>
              <Button
                variant="secondary"
                size="sm"
                class="act-btn"
                :disabled="actionPending"
                aria-label="Restart"
                @click="handleRestart"
              >
                <RotateCcw :size="15" />
                Restart
              </Button>
            </TooltipTrigger>
            <TooltipContent>Restart</TooltipContent>
          </Tooltip>

          <!-- Refresh digest (disabled — no update data yet) -->
          <Tooltip>
            <TooltipTrigger as-child>
              <Button
                variant="default"
                size="sm"
                class="act-btn"
                disabled
                aria-label="Refresh digest"
              >
                <RefreshCw :size="15" />
                Refresh digest
              </Button>
            </TooltipTrigger>
            <TooltipContent>Already current — running the declared digest.</TooltipContent>
          </Tooltip>

          <!-- Inspect -->
          <Tooltip>
            <TooltipTrigger as-child>
              <Button
                variant="secondary"
                size="sm"
                class="act-btn"
                aria-label="Inspect"
                @click="handleInspect"
              >
                <FileJson :size="15" />
                Inspect
              </Button>
            </TooltipTrigger>
            <TooltipContent>Inspect</TooltipContent>
          </Tooltip>

          <!-- Overflow -->
          <DropdownMenu>
            <DropdownMenuTrigger as-child>
              <Button
                variant="secondary"
                size="sm"
                class="act-btn act-btn--icon"
                aria-label="More actions"
              >
                <span class="more-glyph">···</span>
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent>
              <DropdownMenuItem @click="handleCopyId">
                <Copy :size="15" />
                Copy workload ID
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem
                :disabled="isProtected"
                class="item-danger"
                @click="showRemoveConfirm = true"
              >
                <Trash2 :size="15" />
                Remove
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
      </div>

      <!-- detail-grid -->
      <div
        v-if="service"
        class="detail-grid"
      >
        <!-- Left: tabs card -->
        <div class="card">
          <div class="tabs">
            <button
              class="tab"
              :class="{ active: activeTab === 'instances' }"
              @click="activeTab = 'instances'"
            >
              <Layers
                :size="15"
                :stroke-width="1.75"
              />
              Instances
              <span class="faint mono">{{ tasks.length }}</span>
            </button>
            <button
              class="tab"
              :class="{ active: activeTab === 'history' }"
              @click="activeTab = 'history'"
            >
              <Activity
                :size="15"
                :stroke-width="1.75"
              />
              Timeline
            </button>
          </div>

          <!-- Instances -->
          <template v-if="activeTab === 'instances'">
            <div class="tbl-wrap">
              <table class="tbl flip">
                <thead>
                  <tr>
                    <th>Instance</th>
                    <th>Node</th>
                    <th>State</th>
                    <th class="num">
                      Uptime
                    </th>
                    <th>Digest</th>
                  </tr>
                </thead>
                <tbody>
                  <tr
                    v-for="task in tasks"
                    :key="task.taskId"
                  >
                    <th
                      scope="row"
                      data-label="Task"
                      class="rowhead mono"
                    >
                      {{ service.serviceId.slice(0, 7) }}.{{ task.slot ?? '?' }}
                    </th>
                    <td data-label="Node">
                      <NodeChip
                        v-if="task.nodeId"
                        :node-id="task.nodeId"
                      />
                      <span
                        v-else
                        class="faint"
                      >—</span>
                    </td>
                    <td data-label="State">
                      <StatusBadge :status="toTaskState(task.currentState)" />
                      <span
                        v-if="task.error"
                        class="task-err"
                      >{{ task.error }}</span>
                    </td>
                    <td
                      data-label="Uptime"
                      class="num"
                    >
                      {{ fmtUptime(task.startedAt) }}
                    </td>
                    <td
                      data-label="Digest"
                      class="mono digest-col"
                    >
                      {{ fmtDigest(task.image) }}
                    </td>
                  </tr>
                  <tr v-if="!tasks.length">
                    <td
                      colspan="5"
                      class="empty-cell"
                    >
                      No tasks found.
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </template>

          <!-- Timeline -->
          <template v-else>
            <div class="card-b">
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
                  <span class="tx">
                    {{ event.action }}
                    <span
                      v-if="event.actor"
                      class="src"
                    >{{ event.actor }}</span>
                  </span>
                </div>
              </div>
              <p
                v-else
                class="subtle card-note"
              >
                No changes recorded in this window.
              </p>
            </div>
          </template>
        </div>

        <!-- Right column -->
        <div class="right-col">
          <!-- Image & update card -->
          <div class="card">
            <div class="card-h">
              <span class="ico">
                <Layers
                  :size="16"
                  :stroke-width="1.75"
                />
              </span>
              <span class="t">Image &amp; update</span>
              <span class="right">
                <UpdateBadge :update-status="service.updateState ?? undefined" />
              </span>
            </div>
            <div class="card-b">
              <div class="digest">
                <div class="digline">
                  <span class="tag">Declared ref</span>
                  <span class="hash declared mono">{{ service.imageRef }}</span>
                </div>
                <div class="digline">
                  <span class="tag">Running</span>
                  <span class="hash same mono">{{ fmtDigest(service.imageDigest) }}</span>
                </div>
              </div>

              <div class="updnote">
                <div class="us">
                  Status: {{ service.updateState ?? '—' }}
                </div>
                <div class="um">
                  Digest refresh will pull the latest image resolving to the declared tag without changing the declared reference.
                </div>
              </div>

              <div class="scope">
                <WifiOff
                  :size="14"
                  style="color: var(--ok); flex: none; margin-top: 1px"
                />
                Observability, not deployment authoring. DriftLock surfaces the update/rollback record — it does not change your IaC.
              </div>
            </div>
          </div>

          <!-- Runtime & placement card -->
          <div class="card">
            <div class="card-h">
              <span class="ico">
                <Activity
                  :size="16"
                  :stroke-width="1.75"
                />
              </span>
              <span class="t">Runtime &amp; placement</span>
            </div>
            <div class="card-b">
              <div class="kv">
                <span class="k">Replicas</span>
                <span class="v mono">{{ replicaText }}</span>
                <span class="k">Mode</span>
                <span class="v">{{ service.mode ?? '—' }}</span>
                <span class="k">Stack</span>
                <span class="v mono">{{ service.stackName ?? '—' }}</span>
                <span class="k">Update state</span>
                <span class="v">{{ service.updateState ?? 'idle' }}</span>
              </div>
            </div>
          </div>
        </div>
      </div>

      <!-- Loading skeleton -->
      <div
        v-else-if="servicePending"
        class="skel-page"
      />
    </div>

    <ConfirmDangerDialog
      :open="showRemoveConfirm"
      title="Remove service"
      :description="`Remove ${service?.name} from the cluster? This stops all tasks and deletes the service.`"
      confirm-label="Remove"
      :protected="isProtected"
      @confirm="handleRemove"
      @cancel="showRemoveConfirm = false"
    />

    <InspectDrawer
      :open="showInspect"
      :title="service?.name ?? serviceId"
      :data="inspectData"
      :loading="inspectLoading"
      @close="showInspect = false"
    />
  </TooltipProvider>
</template>

<style scoped>
.detail {
  display: flex;
  flex-direction: column;
  gap: 20px;
}

.page-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  flex-wrap: wrap;
  line-height: normal;
}

.back-btn {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1);
  font-size: var(--text-sm);
  color: var(--fg-muted);
  background: none;
  border: none;
  padding: 0 0 8px;
  cursor: pointer;
}

.back-btn:hover {
  color: var(--fg);
}

.title-skel {
  height: 32px;
  width: 240px;
  background: var(--surface-3);
  border-radius: var(--radius-md);
}

.detail-title {
  font-size: var(--text-3xl);
  font-weight: var(--weight-semibold);
  color: var(--fg);
  margin: 0;
  letter-spacing: -0.01em;
  display: flex;
  align-items: center;
  gap: var(--space-3);
  flex-wrap: wrap;
}

.wl-substatus {
  display: flex;
  align-items: center;
  gap: var(--space-2-5);
  flex-wrap: wrap;
  margin-top: 0;
  font-size: var(--text-sm);
  color: var(--fg-muted);
}

.wl-substatus .mono {
  font-family: var(--font-mono);
  color: var(--fg);
}

.img-ref {
  font-family: var(--font-mono);
  font-size: var(--text-caption);
  max-width: 260px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.faint {
  color: var(--fg-faint);
}

.mono {
  font-family: var(--font-mono);
}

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

.act-btn--icon {
  padding: 0 var(--space-2-5) !important;
}

.item-danger {
  color: var(--danger-fg);
}

.item-danger:hover {
  color: var(--danger-fg);
  background: var(--danger-bg);
}

.more-glyph {
  font-size: var(--text-xl);
  line-height: 1;
  letter-spacing: var(--space-0-5);
}

.detail-grid {
  display: grid;
  grid-template-columns: 1fr 320px;
  gap: var(--space-4);
  align-items: start;
}

@media (max-width: 1024px) {
  .detail-grid {
    grid-template-columns: 1fr;
  }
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

.card-h .t {
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
}

.card-h .ico {
  color: var(--fg-subtle);
}

.card-h .right {
  margin-left: auto;
  display: flex;
  align-items: center;
  gap: var(--space-2);
}

.card-b {
  padding: var(--space-4);
}

.card-note {
  font-size: var(--text-sm);
  padding: var(--space-2) 0;
}

.tabs {
  display: flex;
  gap: var(--space-0-5);
  border-bottom: 1px solid var(--border-subtle);
  padding: 0 var(--space-3);
}

.tab {
  height: 36px;
  padding: 0 var(--space-3);
  display: flex;
  align-items: center;
  gap: var(--space-2);
  font-size: var(--text-sm);
  font-weight: var(--weight-medium);
  color: var(--fg-subtle);
  border-bottom: 2px solid transparent;
  margin-bottom: -1px;
  background: none;
  border-top: none;
  border-left: none;
  border-right: none;
  cursor: pointer;
}

.tab:hover {
  color: var(--fg);
}

.tab.active {
  color: var(--fg);
  border-bottom-color: var(--primary);
}

.tbl-wrap {
  overflow-x: auto;
}

.tbl {
  width: 100%;
  border-collapse: collapse;
  font-size: var(--text-sm);
}

.tbl th,
.tbl td {
  padding: var(--density-cell-padding-y) var(--space-4);
  text-align: left;
  border-bottom: 1px solid var(--border-subtle);
}

.tbl th {
  font-family: var(--font-cond);
  font-size: var(--text-nano);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  color: var(--fg-faint);
  font-weight: var(--weight-semibold);
}

.tbl tbody tr:last-child td,
.tbl tbody tr:last-child th {
  border-bottom: none;
}

.tbl tbody tr:hover {
  background: var(--surface-2);
}

.tbl .num {
  text-align: right;
  font-variant-numeric: tabular-nums;
}

.rowhead {
  font-family: var(--font-mono);
  font-size: var(--text-caption);
  color: var(--fg);
  white-space: nowrap;
}

.digest-col {
  font-size: var(--text-caption);
  color: var(--fg-muted);
}

.task-err {
  font-size: var(--text-micro);
  color: var(--danger-fg);
  font-family: var(--font-mono);
  margin-left: var(--space-2);
}

.empty-cell {
  color: var(--fg-muted);
  font-size: var(--text-sm);
  text-align: center;
  padding: var(--space-6) var(--space-4) !important;
}

.timeline {
  display: flex;
  flex-direction: column;
}

.tl-row {
  display: flex;
  gap: var(--space-3);
  padding: var(--space-2-5) 0;
  border-bottom: 1px solid var(--border-subtle);
}

.tl-row:last-child {
  border-bottom: none;
}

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

.tl-row.ok .dot {
  background: var(--ok);
}

.tl-row.info .dot {
  background: var(--info);
}

.tl-row.warn .dot {
  background: var(--warn);
}

.tl-row.danger .dot {
  background: var(--danger);
}

.tl-row .tx {
  font-size: var(--text-sm);
  color: var(--fg);
}

.src {
  font-family: var(--font-cond);
  font-size: 9px;
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  color: var(--fg-faint);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-xs);
  padding: 0 var(--space-1-5);
  height: 15px;
  display: inline-flex;
  align-items: center;
  margin-left: var(--space-2);
}

.subtle {
  color: var(--fg-subtle);
}

.digest {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
}

.digline {
  display: flex;
  align-items: baseline;
  gap: var(--space-2-5);
}

.digline .tag {
  font-family: var(--font-cond);
  font-size: var(--text-nano);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  color: var(--fg-faint);
  white-space: nowrap;
  min-width: 80px;
}

.digline .hash {
  font-family: var(--font-mono);
  font-size: var(--text-caption);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--fg-muted);
}

.updnote {
  margin-top: var(--space-3-5);
  padding: var(--space-3) var(--space-3-5);
  background: var(--surface-1);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
}

.updnote .us {
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
}

.updnote .um {
  font-size: var(--text-caption);
  color: var(--fg-muted);
  margin-top: var(--space-1);
  line-height: 1.5;
}

.scope {
  display: flex;
  align-items: flex-start;
  gap: var(--space-2);
  padding: var(--space-2-5) var(--space-3);
  border-radius: var(--radius-md);
  background: var(--surface-1);
  margin-top: var(--space-3-5);
  font-size: var(--text-caption);
  color: var(--fg-muted);
  line-height: 1.5;
}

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

.skel-page {
  height: 200px;
  background: var(--surface-2);
  border-radius: var(--radius-lg);
}
</style>
