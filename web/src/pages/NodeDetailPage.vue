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
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useQuery, useQueryClient } from '@tanstack/vue-query'
import { useToast } from '@/composables/useToast'
import { errorMessage } from '@/api/errors'
import {
  ChevronLeft,
  FileJson,
  Search,
  Trash2,
  Box,
  ScrollText,
  Boxes,
  HardDrive,
  History,
  WifiOff,
  RotateCw,
} from '@lucide/vue'
import { Button } from '@/components/ui/button'
import { nodeKeys, getNode, inspectNode } from '@/api/nodes'
import { taskKeys, listTasks } from '@/api/tasks'
import { auditKeys, listAuditEvents } from '@/api/audit'
import { serviceKeys, listServices } from '@/api/services'
import { imageKeys, listImages } from '@/api/images'
import { prunePlanForNode, pruneNode } from '@/api/mutations'
import { maintenanceKeys } from '@/api/maintenance'
import { formatBytes, prunePolicyNote } from '@/lib/pruneFormat'
import { useNodeDiskPressure } from '@/composables/useProblems'
import { targetResultToOutcome } from '@/lib/maintenanceOutcome'
import StatusBadge from '@/components/StatusBadge.vue'
import AgentPill from '@/components/AgentPill.vue'
import InspectDrawer from '@/components/InspectDrawer.vue'
import ActionBtn from '@/components/detail/ActionBtn.vue'
import RunOutcome from '@/components/maintenance/RunOutcome.vue'
import PrunePlanCategories from '@/components/maintenance/PrunePlanCategories.vue'
import ConfirmDangerDialog from '@/components/ConfirmDangerDialog.vue'
import { fmtEventTime, eventKind } from '@/lib/eventFormat'
import { isAgentUnreachable } from '@/composables/useAgentReachability'
import { useConfirmDeepLink } from '@/composables/useConfirmDeepLink'
import { useSession } from '@/composables/useSession'
import { useAuditResultLabel } from '@/composables/useAuditResultLabel'

const route = useRoute()
const router = useRouter()
const { t } = useI18n()

const auditResultLabel = useAuditResultLabel()
const toast = useToast()
const { watchQueryAction } = useConfirmDeepLink()
const { isAdmin } = useSession()
const queryClient = useQueryClient()
const nodeId = computed(() => route.params['nodeId'] as string)

const showPrune = ref(true)
const showInspect = ref(false)
const inspectData = ref<Record<string, unknown> | null>(null)
const inspectLoading = ref(false)

const { data: node, isPending } = useQuery({
  queryKey: computed(() => nodeKeys.detail(nodeId.value)),
  queryFn: ({ signal }) => getNode(nodeId.value, signal),
})

const { data: tasksData } = useQuery({
  queryKey: computed(() => taskKeys.list({ nodeId: nodeId.value })),
  queryFn: ({ signal }) => listTasks({ nodeId: nodeId.value, limit: 50 }, signal),
})

const { data: auditData } = useQuery({
  queryKey: computed(() => auditKeys.list({ targetId: nodeId.value, limit: 10 })),
  queryFn: ({ signal }) => listAuditEvents({ targetId: nodeId.value, limit: 10 }, signal),
})

const { data: servicesData } = useQuery({
  queryKey: serviceKeys.list(),
  queryFn: ({ signal }) => listServices({ limit: 200 }, signal),
})

const { data: imagesData } = useQuery({
  queryKey: imageKeys.list(),
  queryFn: ({ signal }) => listImages(signal),
})

// fallow-ignore-next-line complexity
const platformByImageRef = computed<Map<string, string>>(() => {
  const result = new Map<string, string>()
  const thisNodeId = nodeId.value
  for (const img of imagesData.value?.items ?? []) {
    const match = (img.nodes ?? []).find((n) => n.nodeId === thisNodeId)
    if (match?.platform) result.set(img.imageRef, match.platform)
  }
  return result
})

const isOffline = computed(() => isAgentUnreachable(node.value?.agentStatus))
const isLeader = computed(() => node.value?.managerStatus === 'leader')
const auditEvents = computed(() => auditData.value?.events ?? [])

// Disk pressure is the same verdict the dashboard's Problems list reports for this node, read from
// the same projection rather than recomputed from a percentage: the thresholds are controller
// config, and two places comparing them independently is how the two surfaces come to disagree.
// It reads as a header badge as well as the reclaimable tile's colour, because the tile is a
// number and the badge is the verdict (ui/nodes.md).
const { severityFor } = useNodeDiskPressure()

// Telemetry is gated on the agent's session, not on whether actions are available. The rest of this
// page keys off isAgentUnreachable, which also covers `degraded` — an agent whose socket is up but
// whose Docker daemon is not — and that is right for actions and wrong here: a degraded agent still
// takes and reports host readings, and hiding them would leave this page saying "unknown" about a
// node the dashboard is at that moment reporting disk pressure for.
const readingStale = computed(() => node.value?.agentStatus === 'offline')
const pressure = computed(() => (readingStale.value ? undefined : severityFor(nodeId.value)))

// An offline agent's last reading stopped being true when its heartbeat did, so the page marks it
// stale rather than showing it as current.
const telemetry = computed(() => (readingStale.value ? undefined : node.value?.telemetry))
const usedPercent = computed(() => telemetry.value?.diskUsedPercent ?? null)
const diskTotalBytes = computed(() => telemetry.value?.diskTotalBytes ?? null)
const reclaimableBytes = computed(() => telemetry.value?.reclaimableBytes ?? null)

// Node-scoped prune preview dispatches to an admin-only endpoint (server.go's adminRouter
// group) — the toggle/note computeds below, not a raw `isAdmin` read in the template.
const pruneNotAdmin = computed(() => !isAdmin.value)
const pruneToggleVisible = computed(() => !isOffline.value && isAdmin.value)

// Command palette deep link (?preview=prune) — opens the same prune preview card the node's
// own "Prune preview" action toggles (command-search.md's "prune preview castor" example).
// Node-scoped prune preview dispatches to an admin-only endpoint (server.go's adminRouter
// group), so the deep link is gated on isAdmin too — a pasted/bookmarked link must not trigger
// it for a viewer.
watchQueryAction('preview', (raw) => (raw === 'prune' ? 'prune' : null), () => !!node.value && isAdmin.value, () => {
  if (isOffline.value) return
  showPrune.value = true
})

// Node-scoped prune preview — the single-node sibling of the prune job's own dry run
// (ui/maintenance.md "Node detail's Prune preview"). Read-only: it loads as soon as the card is
// visible rather than waiting for an explicit action click. `staleTime: Infinity` means toggling
// the card's Show/Hide only re-renders cached data — it never re-dispatches the underlying
// (audited) agent action just from the user re-opening the same page view.
const {
  data: prunePlan,
  isPending: prunePending,
  isError: prunePlanErrored,
  error: prunePlanError,
  refetch: refetchPrunePlan,
} = useQuery({
  queryKey: computed(() => maintenanceKeys.nodePrunePlan(nodeId.value)),
  queryFn: () => prunePlanForNode(nodeId.value),
  // Dispatches to the admin-only POST /nodes/{id}/prune/plan (server.go's adminRouter group) —
  // must never fire for a viewer, regardless of showPrune's default-open state.
  enabled: computed(() => showPrune.value && !isOffline.value && !!node.value && isAdmin.value),
  staleTime: Infinity,
  retry: false,
})

const pruneErrorMsg = computed(() => errorMessage(prunePlanError.value, t('nodes.detail.pruneError')))

type AgentStatus = 'online' | 'degraded' | 'offline'
function toAgentStatus(s: string | null | undefined): AgentStatus {
  if (s === 'online' || s === 'degraded' || s === 'offline') return s
  return 'offline'
}

// fallow-ignore-next-line complexity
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

// Run prune — the node-scoped sibling of the prune job's manual trigger, behind the same
// blast-radius confirmation. The preflight embeds this node's own dry-run plan rather than a
// generic warning: what a prune will delete here is knowable before it runs, and an operator
// confirming a destructive action should be reading that, not a category list.
const showRunPruneConfirm = ref(false)
const pruneRunning = ref(false)

// Each reason names the action the operator is hovering, and the one that applies: an unreachable
// agent, the admin role this action needs, or a prune already on its way.
const runPruneDisabledReason = computed(() => {
  if (isOffline.value) return t('nodes.detail.action.actionsOfflineTitle')
  if (pruneNotAdmin.value) return t('nodes.detail.prune.adminOnly')

  return t('nodes.detail.prune.inProgress')
})

// The plan *is* the target result, with the policy alongside it — one flattened shape, the same one
// the prune job's own dry run reports per node.
const pruneTarget = computed(() => prunePlan.value)

// The plan is a preview and can be stale or absent — the card may never have loaded, or the node
// may have changed since. Its absence disables nothing: the confirmation says so instead, because
// refusing to prune because a preview failed would leave the operator with no way to act on a full
// disk (ui/nodes.md).
const pruneWhatWillHappen = computed(() => {
  const lines: Array<{ kind: 'info' | 'warning' | 'destructive'; text: string }> = []
  const target = pruneTarget.value

  // A failed preview's detail is an error string, not a deletion plan; rendering it as the blast
  // radius would put "agent offline" where "what this will delete" belongs.
  const planned = target?.result !== 'failed' && !!target?.detail

  lines.push({
    kind: 'destructive',
    text: planned
      ? t('nodes.detail.prune.confirm.plan', { detail: target.detail })
      : t('nodes.detail.prune.confirm.planUnknown'),
  })

  if (prunePlan.value?.prunePolicy) {
    lines.push({ kind: 'info', text: prunePolicyNote(prunePlan.value.prunePolicy) })
  }

  lines.push({ kind: 'info', text: t('nodes.detail.prune.confirm.neverTouches') })
  lines.push({ kind: 'info', text: t('nodes.detail.prune.confirm.auditRecorded') })

  return lines
})

async function confirmRunPrune(override: boolean) {
  showRunPruneConfirm.value = false
  pruneRunning.value = true

  try {
    await pruneNode(nodeId.value, override)
    toast.success(t('toast.node.pruneStarted', { name: node.value?.hostname ?? nodeId.value }), {
      actionLabel: t('common.action.viewInActivity'),
      actionTo: '/activity',
    })
    // The run lands in the same history as a scheduled prune, and the space it frees changes this
    // node's own telemetry — both are read from caches this page and the dashboard share.
    //
    // The run *list* is refreshed, not maintenanceKeys.all: the node's prune preview hangs off the
    // same prefix, and invalidating it here would re-dispatch a preview to the agent while the real
    // prune is still running, rendering a mid-prune snapshot as the plan.
    void queryClient.invalidateQueries({ queryKey: maintenanceKeys.runs() })
    void queryClient.invalidateQueries({ queryKey: maintenanceKeys.jobs() })
    void queryClient.invalidateQueries({ queryKey: auditKeys.all })
    void queryClient.invalidateQueries({ queryKey: nodeKeys.all })
  } catch (err) {
    toast.error(errorMessage(err, t('nodes.detail.prune.failed')))
  } finally {
    pruneRunning.value = false
  }
}

async function handleInspect() {
  showInspect.value = true
  inspectLoading.value = true
  try {
    inspectData.value = await inspectNode(nodeId.value)
  } catch (err) {
    inspectData.value = null
    toast.error(errorMessage(err, t('nodes.detail.action.inspect')))
  } finally {
    inspectLoading.value = false
  }
}


</script>

<template>
  <div class="detail">
    <button
      class="back-btn"
      @click="router.push('/nodes')"
    >
      <ChevronLeft
        :size="15"
        :stroke-width="1.75"
      />
      {{ t('nodes.detail.back') }}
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
            >{{ t('nodes.detail.role.leader') }}</span>
            <span
              v-if="pressure"
              class="disktag"
              :class="pressure"
              :title="pressure === 'danger'
                ? t('nodes.card.diskPressure.dangerTitle')
                : t('nodes.card.diskPressure.warnTitle')"
            >
              <HardDrive
                :size="12"
                :stroke-width="1.75"
              />
              {{ t('nodes.detail.diskPressure') }}
            </span>
          </h1>
          <div class="meta">
            <span>{{ node.role === 'manager' ? t('nodes.detail.role.manager') : t('nodes.detail.role.worker') }}</span>
            <span class="faint">·</span>
            <!-- eslint-disable-next-line @intlify/vue-i18n/no-raw-text -->
            <span>Docker <span class="mono">{{ node.engineVersion }}</span></span>
            <span class="faint">·</span>
            <span>{{ t('nodes.detail.heartbeat') }} <span class="mono">{{ formatRelative(node.lastSeenAt) }}</span></span>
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
          {{ t('nodes.detail.offlineBanner', { relative: formatRelative(node.lastSeenAt) }) }}
        </div>
      </div>

      <!-- Action bar -->
      <div class="actions">
        <!-- Inspect -->
        <Button
          variant="secondary"
          size="sm"
          class="act-btn"
          :title="t('nodes.detail.action.inspectTitle')"
          @click="handleInspect"
        >
          <FileJson :size="15" />
          {{ t('nodes.detail.action.inspect') }}
        </Button>

        <!-- Prune preview -->
        <ActionBtn
          :icon="Search"
          :label="t('nodes.detail.action.prunePreview')"
          :disabled="isOffline || pruneNotAdmin"
          :reason="isOffline ? t('nodes.detail.action.inspectOfflineTitle') : t('nodes.detail.pruneAdminOnly')"
          @click="showPrune = !showPrune"
        />

        <!-- Run prune — the node-scoped sibling of the prune job's manual trigger (v0.7). -->
        <ActionBtn
          :icon="Trash2"
          :label="t('nodes.detail.action.runPrune')"
          :disabled="isOffline || pruneNotAdmin || pruneRunning"
          :reason="runPruneDisabledReason"
          @click="showRunPruneConfirm = true"
        />

        <!-- View containers -->
        <Button
          variant="secondary"
          size="sm"
          class="act-btn"
          :title="t('nodes.detail.action.viewContainers')"
          @click="router.push('/containers')"
        >
          <Box :size="15" />
          {{ t('nodes.detail.action.viewContainers') }}
        </Button>

        <!-- View agent logs -->
        <ActionBtn
          :icon="ScrollText"
          :label="t('nodes.detail.action.viewAgentLogs')"
          :disabled="isOffline"
          :reason="t('nodes.detail.action.agentLogsOffline')"
        />
      </div>

      <!-- Summary tiles -->
      <div class="nd-grid">
        <div class="sumcard">
          <div class="k">
            {{ t('nodes.detail.sumcard.agent') }}
          </div>
          <div class="v">
            <AgentPill
              :status="toAgentStatus(node.agentStatus)"
              :pulse="node.agentStatus === 'online'"
            />
          </div>
          <div class="sub">
            {{ t('nodes.detail.sumcard.lastSeen', { relative: formatRelative(node.lastSeenAt) }) }}
          </div>
        </div>
        <div class="sumcard">
          <div class="k">
            {{ t('nodes.detail.sumcard.dockerEngine') }}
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
            {{ t('nodes.detail.sumcard.swarmRole') }}
          </div>
          <div class="v">
            <!-- eslint-disable-next-line @intlify/vue-i18n/no-raw-text -->
            {{ node.role === 'manager' ? t('nodes.detail.role.managerLabel') : t('nodes.detail.role.workerLabel') }}{{ isLeader ? ' · ' + t('nodes.detail.role.leader') : '' }}
          </div>
          <div class="sub">
            {{ t('nodes.detail.sumcard.availability', { value: node.availability }) }}
          </div>
        </div>
        <div class="sumcard">
          <div class="k">
            {{ t('nodes.detail.sumcard.diskReclaimable') }}
          </div>
          <div
            class="v mono summary-small"
            :class="{ 'disk-v--stale': readingStale, 'disk-v--reclaimable': !readingStale && reclaimableBytes !== null }"
          >
            {{ reclaimableBytes === null ? '—' : formatBytes(reclaimableBytes) }}
          </div>
          <div class="sub">
            {{
              readingStale
                ? t('nodes.detail.sumcard.diskUnknown')
                : usedPercent !== null && diskTotalBytes !== null
                  ? t('nodes.detail.sumcard.diskUsed', {
                    percent: Math.round(usedPercent),
                    total: formatBytes(diskTotalBytes),
                  })
                  : t('nodes.detail.sumcard.diskPending')
            }}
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
              <span class="t">{{ t('nodes.detail.card.workloadsOnNode') }}</span>
              <span
                class="right subtle section-count"
              >{{ t('nodes.detail.card.workloadCount', { n: nodeServices.length }) }}</span>
            </div>
            <div class="tbl-wrap">
              <table class="tbl flip">
                <thead>
                  <tr>
                    <th>{{ t('nodes.detail.tableHeaders.workload') }}</th>
                    <th>{{ t('nodes.detail.tableHeaders.image') }}</th>
                    <th>{{ t('nodes.detail.tableHeaders.state') }}</th>
                    <th class="num">
                      {{ t('nodes.detail.tableHeaders.replicas') }}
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
                      class="img-cell"
                    >
                      <span class="mono">{{ svc.imageRef }}</span>
                      <span
                        v-if="platformByImageRef.get(svc.imageRef)"
                        class="platform-sub faint"
                      >{{ platformByImageRef.get(svc.imageRef) }}</span>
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
                      {{ t('nodes.detail.noWorkloads') }}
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
              <span class="t">{{ t('nodes.detail.card.prunePreview') }}</span>
              <span
                v-if="pruneToggleVisible"
                class="right"
              >
                <Button
                  variant="ghost"
                  size="sm"
                  class="toggle-btn"
                  @click="showPrune = !showPrune"
                >
                  {{ showPrune ? t('nodes.detail.action.hidePrune') : t('nodes.detail.action.showPrune') }}
                </Button>
              </span>
            </div>
            <div
              v-if="showPrune || isOffline || pruneNotAdmin"
              class="card-b"
            >
              <div
                v-if="pruneNotAdmin"
                class="subtle prune-note prune-note--inline"
              >
                {{ t('nodes.detail.pruneAdminOnly') }}
              </div>
              <div
                v-else-if="isOffline"
                class="subtle prune-note prune-note--inline"
              >
                <WifiOff
                  :size="15"
                  :stroke-width="1.75"
                />
                {{ t('nodes.detail.pruneOffline', { hostname: node.hostname }) }}
              </div>
              <template v-else>
                <div class="subtle prune-note">
                  {{ t('nodes.detail.pruneDryRun', { hostname: node.hostname }) }}
                </div>

                <div
                  v-if="prunePending"
                  class="prune-empty"
                >
                  {{ t('nodes.detail.prunePending') }}
                </div>
                <div
                  v-else-if="prunePlanErrored"
                  class="prune-error"
                >
                  <span>{{ pruneErrorMsg }}</span>
                  <Button
                    variant="secondary"
                    size="sm"
                    @click="() => refetchPrunePlan()"
                  >
                    <RotateCw :size="13" />
                    {{ t('nodes.detail.action.pruneRetry') }}
                  </Button>
                </div>
                <template v-else-if="prunePlan">
                  <div
                    v-if="prunePlan.result === 'failed'"
                    class="prune-error"
                  >
                    {{ prunePlan.detail ?? t('nodes.detail.pruneError') }}
                  </div>
                  <template v-else>
                    <div class="subtle prune-policy">
                      {{ prunePolicyNote(prunePlan.prunePolicy) }}
                    </div>
                    <PrunePlanCategories :result="prunePlan.prune" />
                    <div class="prune-foot">
                      <RunOutcome
                        :outcome="targetResultToOutcome(prunePlan.result)"
                        :label="t('maintenance.outcome.wouldPrune')"
                      />
                      <span class="subtle">{{ t('nodes.detail.pruneNeverTouched') }}</span>
                    </div>
                  </template>
                </template>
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
            <span class="t">{{ t('nodes.detail.card.recentNodeEvents') }}</span>
          </div>
          <div
            class="card-b card-b--compact"
          >
            <div
              v-if="isOffline"
              class="subtle card-note card-note--compact"
            >
              {{ t('nodes.detail.noEventsOffline', { relative: formatRelative(node.lastSeenAt) }) }}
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
                <span
                  class="dot"
                  role="img"
                  :title="auditResultLabel(event.result)"
                  :aria-label="auditResultLabel(event.result)"
                />
                <span class="tx">{{ event.action }}</span>
              </div>
            </div>
            <p
              v-else
              class="subtle card-note"
            >
              {{ t('nodes.detail.noEvents') }}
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

  <!-- The blast radius is this node's own dry-run plan, not a category list: what a prune deletes
       here is knowable before it runs. The protect-label override is an explicit opt-in and only
       offered to an admin, who is the only role that can reach the endpoint at all. -->
  <ConfirmDangerDialog
    :open="showRunPruneConfirm"
    :title="t('nodes.detail.prune.confirm.title', { name: node?.hostname ?? nodeId })"
    :description="t('nodes.detail.prune.confirm.description')"
    :confirm-label="t('nodes.detail.action.runPrune')"
    scope="node"
    :scope-node="node?.hostname ?? nodeId"
    :what-will-happen="pruneWhatWillHappen"
    :opt-in-label="isAdmin ? t('maintenance.dialog.protectOverrideOptInLabel') : undefined"
    :opt-in-description="isAdmin ? t('maintenance.dialog.protectOverrideOptInDescription') : undefined"
    @confirm="confirmRunPrune"
    @cancel="showRunPruneConfirm = false"
  />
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

/* Reclaimable space is an opportunity, not a fault: it reads in the warn family because it is
   worth acting on, and greys out when the agent that measured it is gone. */
.disk-v--reclaimable {
  color: var(--warn-fg);
}

.disk-v--stale {
  color: var(--fg-faint);
}

.disktag {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1);
  font-family: var(--font-cond);
  font-size: var(--text-nano);
  font-weight: var(--weight-semibold);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  border: 1px solid;
  border-radius: var(--radius-xs);
  padding: var(--space-0-5) var(--space-2);
}

.disktag.warn {
  color: var(--warn-fg);
  background: var(--warn-bg);
  border-color: var(--warn-border);
}

.disktag.danger {
  color: var(--danger-fg);
  background: var(--danger-bg);
  border-color: var(--danger-border);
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

.img-cell {
  font-size: var(--text-caption);
  color: var(--fg-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 240px;
}

.platform-sub {
  display: block;
  font-size: var(--text-micro);
  margin-top: 1px;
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

.prune-policy {
  font-size: var(--text-caption);
  margin-bottom: var(--space-2-5);
}

.prune-error {
  display: flex;
  align-items: center;
  gap: var(--space-3);
  font-size: var(--text-sm);
  color: var(--danger-fg);
}

.prune-foot {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  margin-top: var(--space-2-5);
}

/* .timeline / .tl-row live in styles/main.css — one source for the shared stream. */

.toggle-btn {
  height: 24px !important;
  font-size: var(--text-caption) !important;
  padding: 0 var(--space-2) !important;
}

.table-strong {
  font-weight: var(--weight-semibold);
}
</style>
