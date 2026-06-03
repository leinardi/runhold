<script setup lang="ts">
import { ref, computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useQuery } from '@tanstack/vue-query'
import {
  ChevronLeft,
  FileJson,
  Search,
  Trash2,
  Box,
  ScrollText,
  Boxes,
  History,
  WifiOff,
} from '@lucide/vue'
import { TooltipProvider, Tooltip, TooltipTrigger, TooltipContent } from '@/components/ui/tooltip'
import { Button } from '@/components/ui/button'
import { queryKeys } from '@/composables/useQueryKeys'
import { getNode, inspectNode } from '@/api/nodes'
import { listTasks } from '@/api/tasks'
import { listAuditEvents } from '@/api/audit'
import { listServices } from '@/api/services'
import StatusBadge from '@/components/StatusBadge.vue'
import AgentPill from '@/components/AgentPill.vue'
import InspectDrawer from '@/components/InspectDrawer.vue'

const route = useRoute()
const router = useRouter()
const nodeId = computed(() => route.params['nodeId'] as string)

const showPrune = ref(true)
const showInspect = ref(false)
const inspectData = ref<Record<string, unknown> | null>(null)
const inspectLoading = ref(false)

const { data: node, isPending } = useQuery({
  queryKey: computed(() => queryKeys.node(nodeId.value)),
  queryFn: () => getNode(nodeId.value),
})

const { data: tasksData } = useQuery({
  queryKey: computed(() => queryKeys.tasks({ nodeId: nodeId.value })),
  queryFn: () => listTasks({ nodeId: nodeId.value, limit: 50 }),
})

const { data: auditData } = useQuery({
  queryKey: computed(() => queryKeys.audit({ targetId: nodeId.value, limit: 10 })),
  queryFn: () => listAuditEvents({ targetId: nodeId.value, limit: 10 }),
})

const { data: servicesData } = useQuery({
  queryKey: queryKeys.services(),
  queryFn: () => listServices({ limit: 200 }),
})

const isOffline = computed(() => node.value?.agentStatus === 'offline')
const isLeader = computed(() => node.value?.managerStatus === 'leader')
const auditEvents = computed(() => auditData.value?.events ?? [])

type AgentStatus = 'online' | 'degraded' | 'offline'
function toAgentStatus(s: string | null | undefined): AgentStatus {
  if (s === 'online' || s === 'degraded' || s === 'offline') return s
  return 'offline'
}

function fmtEventTime(dateStr: string): string {
  return new Date(dateStr).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
}
function eventKind(result: string): string {
  if (result === 'success') return 'ok'
  if (result === 'failure') return 'danger'
  return 'warn'
}

function formatRelative(dateStr: string | null | undefined): string {
  if (!dateStr) return '—'
  const ms = Date.now() - new Date(dateStr).getTime()
  const s = Math.floor(ms / 1000)
  if (s < 60) return `${s}s ago`
  const m = Math.floor(s / 60)
  if (m < 60) return `${m}m ago`
  const h = Math.floor(m / 60)
  if (h < 24) return `${h}h ago`
  return `${Math.floor(h / 24)}d ago`
}

const localServiceIds = computed(() => {
  const tasks = tasksData.value?.items ?? []
  return new Set(tasks.filter((t) => t.nodeId === nodeId.value).map((t) => t.serviceId))
})

const nodeServices = computed(() => {
  if (!servicesData.value) return []
  return (servicesData.value.items ?? []).filter((s) => localServiceIds.value.has(s.serviceId))
})

async function handleInspect() {
  showInspect.value = true
  inspectLoading.value = true
  try {
    inspectData.value = await inspectNode(nodeId.value)
  } catch {
    inspectData.value = null
  } finally {
    inspectLoading.value = false
  }
}


</script>

<template>
  <TooltipProvider :delay-duration="300">
    <div class="detail">
      <button
        class="back-btn"
        @click="router.push('/nodes')"
      >
        <ChevronLeft
          :size="15"
          :stroke-width="1.75"
        />
        Nodes
      </button>

      <template v-if="isPending">
        <div class="title-skel" />
      </template>
      <template v-else-if="node">
        <!-- Node head -->
        <div class="nd-head">
          <div style="flex: 1">
            <h1 class="detail-title">
              {{ node.hostname }}
              <AgentPill
                :status="toAgentStatus(node.agentStatus)"
                :pulse="node.agentStatus === 'online'"
              />
              <span
                v-if="isLeader"
                class="leadtag"
              >leader</span>
            </h1>
            <div class="meta">
              <span>{{ node.role === 'manager' ? 'Swarm manager' : 'Swarm worker' }}</span>
              <span class="faint">·</span>
              <span>Docker <span class="mono">{{ node.engineVersion }}</span></span>
              <span class="faint">·</span>
              <span>heartbeat <span class="mono">{{ formatRelative(node.lastSeenAt) }}</span></span>
            </div>
          </div>
        </div>

        <!-- Offline banner -->
        <div
          v-if="isOffline"
          class="banner warn"
        >
          <span class="x">
            <WifiOff
              :size="17"
              :stroke-width="1.75"
            />
          </span>
          <div class="body">
            This node's agent is unreachable. Last contact
            <b>{{ formatRelative(node.lastSeenAt) }}</b>. Read-only inventory is shown below and may be stale —
            logs, terminal, prune, restart, and remove are unavailable on this node.
          </div>
        </div>

        <!-- Action bar -->
        <div class="actions">
          <!-- Inspect -->
          <Button
            variant="secondary"
            size="sm"
            class="act-btn"
            @click="handleInspect"
          >
            <FileJson :size="15" />
            Inspect
          </Button>

          <!-- Prune preview -->
          <Tooltip>
            <TooltipTrigger as-child>
              <Button
                variant="secondary"
                size="sm"
                class="act-btn"
                :disabled="isOffline"
                @click="showPrune = !showPrune"
              >
                <Search :size="15" />
                Prune preview
              </Button>
            </TooltipTrigger>
            <TooltipContent v-if="isOffline">
              Agent offline — cannot reach the Docker engine
            </TooltipContent>
          </Tooltip>

          <!-- Run prune -->
          <Tooltip>
            <TooltipTrigger as-child>
              <Button
                variant="secondary"
                size="sm"
                class="act-btn"
                :disabled="isOffline"
              >
                <Trash2 :size="15" />
                Run prune
              </Button>
            </TooltipTrigger>
            <TooltipContent v-if="isOffline">
              Agent offline — actions are disabled on this node
            </TooltipContent>
          </Tooltip>

          <!-- View containers -->
          <Button
            variant="secondary"
            size="sm"
            class="act-btn"
            @click="router.push('/containers')"
          >
            <Box :size="15" />
            View containers
          </Button>

          <!-- View agent logs -->
          <Tooltip>
            <TooltipTrigger as-child>
              <Button
                variant="ghost"
                size="sm"
                class="act-btn"
                :disabled="isOffline"
              >
                <ScrollText :size="15" />
                View agent logs
              </Button>
            </TooltipTrigger>
            <TooltipContent v-if="isOffline">
              Agent offline — no live log stream
            </TooltipContent>
          </Tooltip>
        </div>

        <!-- Summary tiles -->
        <div class="nd-grid">
          <div class="sumcard">
            <div class="k">
              Agent
            </div>
            <div class="v">
              <AgentPill
                :status="toAgentStatus(node.agentStatus)"
                :pulse="node.agentStatus === 'online'"
              />
            </div>
            <div class="sub">
              last seen {{ formatRelative(node.lastSeenAt) }}
            </div>
          </div>
          <div class="sumcard">
            <div class="k">
              Docker engine
            </div>
            <div
              class="v mono summary-small"
            >
              {{ node.engineVersion }}
            </div>
            <div class="sub">
              {{ node.addr ?? '—' }}
            </div>
          </div>
          <div class="sumcard">
            <div class="k">
              Swarm role
            </div>
            <div class="v">
              {{ node.role === 'manager' ? 'Manager' : 'Worker' }}{{ isLeader ? ' · leader' : '' }}
            </div>
            <div class="sub">
              availability {{ node.availability }}
            </div>
          </div>
          <div class="sumcard">
            <div class="k">
              Disk reclaimable
            </div>
            <div
              class="v mono summary-small"
              :style="{ color: isOffline ? 'var(--fg-faint)' : 'var(--warn-fg)' }"
            >
              —
            </div>
            <div class="sub">
              {{ isOffline ? 'unknown · stale' : 'disk data pending v0.3' }}
            </div>
          </div>
        </div>

        <!-- Detail grid -->
        <div class="detail-grid">
          <div class="left-col">
            <!-- Workloads card -->
            <div class="card">
              <div class="card-h">
                <span class="ico">
                  <Boxes
                    :size="16"
                    :stroke-width="1.75"
                  />
                </span>
                <span class="t">Workloads on this node</span>
                <span
                  class="right subtle section-count"
                >{{ nodeServices.length }} workloads</span>
              </div>
              <div class="tbl-wrap">
                <table class="tbl flip">
                  <thead>
                    <tr>
                      <th>Workload</th>
                      <th>Image</th>
                      <th>State</th>
                      <th class="num">
                        Replicas
                      </th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr
                      v-for="svc in nodeServices"
                      :key="svc.serviceId"
                    >
                      <td
                        data-label="Workload"
                        class="table-strong"
                      >
                        {{ svc.name }}
                      </td>
                      <td
                        data-label="Image"
                        class="img-cell mono"
                      >
                        {{ svc.imageRef }}
                      </td>
                      <td data-label="State">
                        <StatusBadge
                          :status="(svc.replicasRunning ?? 0) === (svc.replicasDesired ?? 0) ? 'running' : 'failed'"
                        />
                      </td>
                      <td
                        data-label="Replicas"
                        class="num"
                      >
                        {{ svc.replicasRunning ?? 0 }} / {{ svc.replicasDesired ?? 0 }}
                      </td>
                    </tr>
                    <tr v-if="!nodeServices.length">
                      <td
                        colspan="4"
                        class="empty-cell"
                      >
                        No workloads on this node.
                      </td>
                    </tr>
                  </tbody>
                </table>
              </div>
            </div>

            <!-- Prune preview card -->
            <div class="card">
              <div class="card-h">
                <span class="ico">
                  <Search
                    :size="16"
                    :stroke-width="1.75"
                  />
                </span>
                <span class="t">Prune preview</span>
                <span
                  v-if="!isOffline"
                  class="right"
                >
                  <Button
                    variant="ghost"
                    size="sm"
                    class="toggle-btn"
                    @click="showPrune = !showPrune"
                  >
                    {{ showPrune ? 'Hide' : 'Show' }}
                  </Button>
                </span>
              </div>
              <div
                v-if="showPrune || isOffline"
                class="card-b"
              >
                <div
                  v-if="isOffline"
                  class="subtle prune-note prune-note--inline"
                >
                  <WifiOff
                    :size="15"
                    :stroke-width="1.75"
                  />
                  Prune preview is unavailable while
                  <span class="mono">{{ node.hostname }}</span>'s agent is offline.
                </div>
                <template v-else>
                  <div
                    class="subtle prune-note"
                  >
                    Dry-run of <span class="mono">docker system prune</span> on
                    <span class="mono">{{ node.hostname }}</span>.
                    Running resources are never touched. Review before you run.
                  </div>
                  <div class="prune-empty">
                    Prune data requires agent v0.3+.
                  </div>
                </template>
              </div>
            </div>
          </div>

          <!-- Recent node events -->
          <div class="card">
            <div class="card-h">
              <span class="ico">
                <History
                  :size="16"
                  :stroke-width="1.75"
                />
              </span>
              <span class="t">Recent node events</span>
            </div>
            <div
              class="card-b card-b--compact"
            >
              <div
                v-if="isOffline"
                class="subtle card-note card-note--compact"
              >
                No events since the agent went offline at
                <span class="mono">{{ formatRelative(node.lastSeenAt) }}</span>.
              </div>
              <div
                v-else-if="auditEvents.length"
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
              <p
                v-else
                class="subtle card-note"
              >
                No events recorded for this node.
              </p>
            </div>
          </div>
        </div>
      </template>
    </div>

    <InspectDrawer
      :open="showInspect"
      :title="node?.hostname ?? nodeId"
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

.back-btn:hover {
  color: var(--fg);
}

.title-skel {
  height: 32px;
  width: 240px;
  background: var(--surface-3);
  border-radius: var(--radius-md);
}

.nd-head {
  display: flex;
  align-items: flex-start;
  gap: var(--space-4);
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
  gap: var(--space-3);
  flex-wrap: wrap;
}

.leadtag {
  font-family: var(--font-cond);
  font-size: var(--text-nano);
  font-weight: var(--weight-semibold);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  color: var(--fg-subtle);
  background: var(--surface-3);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-xs);
  padding: var(--space-0-5) var(--space-2);
}

.meta {
  display: flex;
  align-items: center;
  gap: var(--space-2-5);
  flex-wrap: wrap;
  margin-top: var(--space-2);
  font-size: var(--text-sm);
  color: var(--fg-muted);
}

.mono {
  font-family: var(--font-mono);
}

.faint {
  color: var(--fg-faint);
}

.subtle {
  color: var(--fg-subtle);
}

.banner {
  display: flex;
  align-items: flex-start;
  gap: var(--space-3);
  padding: var(--space-3) var(--space-4);
  border-radius: var(--radius-md);
  font-size: var(--text-sm);
  line-height: 1.5;
}

.banner.warn {
  background: var(--warn-bg);
  border: 1px solid var(--warn-border);
  color: var(--warn-fg);
}

.banner .x {
  flex: none;
  margin-top: 1px;
}

.actions {
  display: flex;
  align-items: center;
  gap: var(--space-1-5);
  flex-wrap: wrap;
}

.act-btn {
  height: 30px !important;
  padding: 0 var(--space-3) !important;
  font-size: var(--text-sm) !important;
  display: inline-flex !important;
  align-items: center !important;
  gap: var(--space-1-5) !important;
}

.nd-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(160px, 1fr));
  gap: var(--space-3);
}

.sumcard {
  background: var(--surface-1);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
  padding: var(--space-3-5) var(--space-4);
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
}

.sumcard .k {
  font-family: var(--font-cond);
  font-size: var(--text-nano);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  color: var(--fg-faint);
}

.sumcard .v {
  font-size: var(--text-lg);
  font-weight: var(--weight-semibold);
  color: var(--fg);
}

.sumcard .sub {
  font-size: var(--text-caption);
  color: var(--fg-subtle);
}

.summary-small {
  font-size: var(--text-base);
}

.section-count {
  font-size: var(--text-caption);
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

.left-col {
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
}

.card-b {
  padding: var(--space-4);
}

.card-b--compact {
  padding-top: var(--space-1-5);
  padding-bottom: var(--space-1-5);
}

.card-note {
  font-size: var(--text-sm);
  padding: var(--space-2) 0;
  line-height: var(--lh-normal);
}

.card-note--compact {
  padding: var(--space-1-5) 0;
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

.tbl tbody tr:last-child td {
  border-bottom: none;
}

.tbl tbody tr:hover {
  background: var(--surface-2);
}

.tbl .num {
  text-align: right;
}

.img-cell {
  font-size: var(--text-caption);
  color: var(--fg-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 240px;
}

.empty-cell {
  color: var(--fg-muted);
  text-align: center;
  padding: 20px !important;
}

.prune-empty {
  font-size: var(--text-sm);
  color: var(--fg-muted);
}

.prune-note {
  font-size: var(--text-caption);
  line-height: var(--lh-normal);
  margin-bottom: var(--space-3);
}

.prune-note--inline {
  display: flex;
  gap: var(--space-2);
  align-items: center;
  margin-bottom: 0;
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

.tl-row.ok .dot { background: var(--ok); }
.tl-row.info .dot { background: var(--info); }
.tl-row.warn .dot { background: var(--warn); }
.tl-row.danger .dot { background: var(--danger); }

.tl-row .tx {
  font-size: var(--text-sm);
  color: var(--fg);
}

.toggle-btn {
  height: 24px !important;
  font-size: var(--text-caption) !important;
  padding: 0 var(--space-2) !important;
}

.table-strong {
  font-weight: var(--weight-semibold);
}
</style>
