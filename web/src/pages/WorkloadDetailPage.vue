<script setup lang="ts">
import { ref, computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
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
import { serviceKeys, getService } from '@/api/services'
import { taskKeys, listTasks } from '@/api/tasks'
import { auditKeys, listAuditEvents } from '@/api/audit'
import { restartService, deleteService } from '@/api/mutations'
import { errorMessage } from '@/api/client'
import { useToast } from '@/composables/useToast'
import { Button } from '@/components/ui/button'
import StatusBadge from '@/components/StatusBadge.vue'
import UpdateBadge from '@/components/UpdateBadge.vue'
import TypeChip from '@/components/TypeChip.vue'
import NodeChip from '@/components/NodeChip.vue'
import StaleMarker from '@/components/StaleMarker.vue'
import ConfirmDangerDialog from '@/components/ConfirmDangerDialog.vue'
import RuntimeDrawer from '@/components/RuntimeDrawer.vue'
import DropdownMenu from '@/components/ui/dropdown-menu/DropdownMenu.vue'
import DropdownMenuTrigger from '@/components/ui/dropdown-menu/DropdownMenuTrigger.vue'
import DropdownMenuContent from '@/components/ui/dropdown-menu/DropdownMenuContent.vue'
import DropdownMenuItem from '@/components/ui/dropdown-menu/DropdownMenuItem.vue'
import DropdownMenuSeparator from '@/components/ui/dropdown-menu/DropdownMenuSeparator.vue'
import { fmtEventTime, eventKind } from '@/lib/eventFormat'

const route = useRoute()
const { t } = useI18n()
const router = useRouter()
const queryClient = useQueryClient()
const toast = useToast()
const serviceId = computed(() => route.params['workloadId'] as string)

type RuntimeTab = 'logs' | 'terminal' | 'inspect'

const activeTab = ref<'instances' | 'history'>('instances')
const showRemoveConfirm = ref(false)
const showRuntime = ref(false)
const runtimeTab = ref<RuntimeTab>('inspect')
const actionPending = ref(false)

const { data: service, isPending: servicePending } = useQuery({
  queryKey: computed(() => serviceKeys.detail(serviceId.value)),
  queryFn: ({ signal }) => getService(serviceId.value, signal),
})

const { data: tasksData } = useQuery({
  queryKey: computed(() => taskKeys.list({ serviceId: serviceId.value })),
  queryFn: ({ signal }) => listTasks({ serviceId: serviceId.value, limit: 50 }, signal),
})

const { data: auditData } = useQuery({
  queryKey: computed(() => auditKeys.list({ targetId: serviceId.value, limit: 20 })),
  queryFn: ({ signal }) => listAuditEvents({ targetId: serviceId.value, limit: 20 }, signal),
})

const isProtected = computed(() => service.value?.labels?.['driftlock.protect'] === 'true')

// fallow-ignore-next-line complexity
const serviceStatus = computed(() => {
  if (!service.value) return 'pending' as const
  const r = service.value.replicasRunning ?? 0
  const d = service.value.replicasDesired ?? 0
  if (d === 0) return 'paused' as const
  if (r === d) return 'running' as const
  if (r === 0) return 'failed' as const
  return 'pending' as const
})

// fallow-ignore-next-line complexity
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

// fallow-ignore-next-line complexity
function fmtDigest(d: string | null | undefined): string {
  if (!d || d === '—') return '—'
  let s = String(d)
  if (!s.startsWith('sha256:')) s = 'sha256:' + s
  const hex = s.slice(7)
  if (hex.includes('…')) return s
  if (hex.length <= 13) return s
  return 'sha256:' + hex.slice(0, 9) + '…' + hex.slice(-4)
}

// fallow-ignore-next-line complexity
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

// fallow-ignore-next-line complexity
async function handleRestart() {
  actionPending.value = true
  try {
    await restartService(serviceId.value)
    toast.success(t('toast.workload.restartStarted', { name: service.value?.name ?? serviceId.value }), {
      actionLabel: t('common.action.viewInActivity'),
      actionTo: '/activity',
    })
    void queryClient.invalidateQueries({ queryKey: serviceKeys.detail(serviceId.value) })
    void queryClient.invalidateQueries({ queryKey: auditKeys.all })
  } catch (err) {
    toast.error(errorMessage(err, t('toast.workload.restartError', { name: service.value?.name ?? serviceId.value })))
  } finally {
    actionPending.value = false
  }
}

// fallow-ignore-next-line complexity
async function handleRemove() {
  showRemoveConfirm.value = false
  actionPending.value = true
  try {
    await deleteService(serviceId.value)
    toast.success(t('toast.workload.removeSuccess', { name: service.value?.name ?? serviceId.value }))
    void queryClient.invalidateQueries({ queryKey: serviceKeys.all })
    await router.push('/workloads')
  } catch (err) {
    toast.error(errorMessage(err, t('toast.workload.removeError', { name: service.value?.name ?? serviceId.value })))
  } finally {
    actionPending.value = false
  }
}

function openRuntime(tab: RuntimeTab) {
  runtimeTab.value = tab
  showRuntime.value = true
}

async function handleCopyId() {
  await navigator.clipboard.writeText(serviceId.value)
  toast.success(t('toast.workload.idCopied'))
}

</script>

<template>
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
          {{ t('workloads.detail.back') }}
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
        :aria-label="t('workloads.detail.actionsAriaLabel', { name: service.name })"
      >
        <!-- Logs -->
        <Button
          variant="secondary"
          size="sm"
          class="act-btn"
          :aria-label="t('workloads.detail.action.logs')"
          :title="t('workloads.detail.action.logs')"
          @click="openRuntime('logs')"
        >
          <ScrollText :size="15" />
          {{ t('workloads.detail.action.logs') }}
        </Button>

        <!-- Terminal -->
        <Button
          variant="secondary"
          size="sm"
          class="act-btn"
          :aria-label="t('workloads.detail.action.terminal')"
          :title="t('common.hint.terminalV03')"
          @click="openRuntime('terminal')"
        >
          <SquareTerminal :size="15" />
          {{ t('workloads.detail.action.terminal') }}
        </Button>

        <!-- Restart -->
        <Button
          variant="secondary"
          size="sm"
          class="act-btn"
          :disabled="actionPending"
          :aria-label="t('workloads.detail.action.restart')"
          :title="t('workloads.detail.action.restart')"
          @click="handleRestart"
        >
          <RotateCcw :size="15" />
          {{ t('workloads.detail.action.restart') }}
        </Button>

        <!-- Refresh digest (disabled — no update data yet) -->
        <span :title="t('workloads.detail.alreadyCurrent')">
          <Button
            variant="default"
            size="sm"
            class="act-btn"
            disabled
            :aria-label="t('workloads.detail.action.refreshDigest')"
          >
            <RefreshCw :size="15" />
            {{ t('workloads.detail.action.refreshDigest') }}
          </Button>
        </span>

        <!-- Inspect -->
        <Button
          variant="secondary"
          size="sm"
          class="act-btn"
          :aria-label="t('workloads.detail.action.inspect')"
          :title="t('workloads.detail.action.inspect')"
          @click="openRuntime('inspect')"
        >
          <FileJson :size="15" />
          {{ t('workloads.detail.action.inspect') }}
        </Button>

        <!-- Overflow -->
        <DropdownMenu>
          <DropdownMenuTrigger as-child>
            <Button
              variant="secondary"
              size="sm"
              class="act-btn act-btn--icon"
              :aria-label="t('workloads.detail.action.moreActions')"
              :title="t('workloads.detail.action.moreActions')"
            >
              <!-- eslint-disable-next-line @intlify/vue-i18n/no-raw-text -->
              <span class="more-glyph">···</span>
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent>
            <DropdownMenuItem @click="handleCopyId">
              <Copy :size="15" />
              {{ t('workloads.card.action.copyId') }}
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem
              :disabled="isProtected"
              class="item-danger"
              @click="showRemoveConfirm = true"
            >
              <Trash2 :size="15" />
              {{ t('common.action.remove') }}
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
            {{ t('workloads.detail.tabs.instances') }}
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
            {{ t('workloads.detail.tabs.timeline') }}
          </button>
        </div>

        <!-- Instances -->
        <template v-if="activeTab === 'instances'">
          <div class="tbl-wrap">
            <table class="tbl flip">
              <thead>
                <tr>
                  <th>{{ t('workloads.detail.tableHeaders.instance') }}</th>
                  <th>{{ t('workloads.detail.tableHeaders.node') }}</th>
                  <th>{{ t('workloads.detail.tableHeaders.state') }}</th>
                  <th class="num">
                    {{ t('workloads.detail.tableHeaders.uptime') }}
                  </th>
                  <th>{{ t('workloads.detail.tableHeaders.digest') }}</th>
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
                    <!-- eslint-disable-next-line @intlify/vue-i18n/no-raw-text -->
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
                    {{ t('workloads.detail.noTasks') }}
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
              {{ t('workloads.detail.noChanges') }}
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
            <span class="t">{{ t('workloads.detail.card.imageUpdate') }}</span>
            <span class="right">
              <UpdateBadge :update-status="service.updateState ?? undefined" />
            </span>
          </div>
          <div class="card-b">
            <div class="digest">
              <div class="digline">
                <span class="tag">{{ t('workloads.detail.fields.declaredRef') }}</span>
                <span class="hash declared mono">{{ service.imageRef }}</span>
              </div>
              <div class="digline">
                <span class="tag">{{ t('workloads.detail.fields.running') }}</span>
                <span class="hash same mono">{{ fmtDigest(service.imageDigest) }}</span>
              </div>
            </div>

            <div class="updnote">
              <div class="us">
                {{ t('workloads.detail.fields.status', { status: service.updateState ?? '—' }) }}
              </div>
              <div class="um">
                {{ t('workloads.detail.digestRefreshNote') }}
              </div>
            </div>

            <div class="scope">
              <WifiOff
                :size="14"
                style="color: var(--ok); flex: none; margin-top: 1px"
              />
              {{ t('workloads.detail.iacNote') }}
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
            <span class="t">{{ t('workloads.detail.card.runtimePlacement') }}</span>
          </div>
          <div class="card-b">
            <div class="kv">
              <span class="k">{{ t('workloads.detail.fields.replicas') }}</span>
              <span class="v mono">{{ replicaText }}</span>
              <span class="k">{{ t('workloads.detail.fields.mode') }}</span>
              <span class="v">{{ service.mode ?? '—' }}</span>
              <span class="k">{{ t('workloads.detail.fields.stack') }}</span>
              <span class="v mono">{{ service.stackName ?? '—' }}</span>
              <span class="k">{{ t('workloads.detail.fields.updateState') }}</span>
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
    :title="t('workloads.dialog.removeTitle')"
    :description="t('workloads.dialog.removeDescription', { name: service?.name ?? '' })"
    :confirm-label="t('workloads.dialog.removeConfirm')"
    :protected="isProtected"
    @confirm="handleRemove"
    @cancel="showRemoveConfirm = false"
  />

  <RuntimeDrawer
    v-if="service"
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
