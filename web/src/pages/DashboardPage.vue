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
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useQuery, useQueryClient } from '@tanstack/vue-query'
import { ArrowDownCircle, ArrowUpCircle, CalendarClock, ChevronRight, History, RefreshCw, ShieldCheck, Trash2, TriangleAlert } from '@lucide/vue'
import { nodeKeys, listNodes } from '@/api/nodes'
import { containerKeys, listContainers } from '@/api/containers'
import { listTasks, taskKeys } from '@/api/tasks'
import { agentKeys, listAgents } from '@/api/agents'
import { serviceKeys, listServices } from '@/api/services'
import { listWorkloads, workloadKeys } from '@/api/workloads'
import { auditKeys, listAuditEvents } from '@/api/audit'
import { listJobs, maintenanceKeys } from '@/api/maintenance'
import { refreshDigest } from '@/api/mutations'
import { useProblems } from '@/composables/useProblems'
import { formatBytes } from '@/lib/pruneFormat'
import { useSession } from '@/composables/useSession'
import { useToast } from '@/composables/useToast'
import { useRelativeTime } from '@/composables/useTimeFormat'
import { hostnamesOf } from '@/composables/useNodeNames'
import { errorMessage } from '@/api/errors'
import { showReleaseToast } from '@/lib/releaseToast'
import InventoryStrip from '@/components/InventoryStrip.vue'
import ProblemRow from '@/components/ProblemRow.vue'
import ActivityListHeader from '@/components/ActivityListHeader.vue'
import ActivityRow from '@/components/ActivityRow.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorBanner from '@/components/ErrorBanner.vue'
import DigestRefreshDialog from '@/components/DigestRefreshDialog.vue'
import PageHead from '@/components/PageHead.vue'
import type { Service } from '@/api/services'

const { t } = useI18n()
const { problems, count: problemCount, isPending: problemsPending, isError: problemsError } = useProblems()
const { isAdmin, isSessionPending } = useSession()
const queryClient = useQueryClient()
const toast = useToast()
const refreshTarget = ref<Service | null>(null)
const refreshingIds = ref(new Set<string>())

const { data: servicesData, isPending: servicesPending, isError: servicesError } = useQuery({
  queryKey: serviceKeys.list(),
  queryFn: ({ signal }) => listServices({ limit: 200 }, signal),
})

// The Workloads tile counts every tracked workload, Compose and standalone too (ui/dashboard.md).
const { data: workloadsData, isPending: workloadsPending } = useQuery({
  queryKey: workloadKeys.list({ limit: 1 }),
  queryFn: ({ signal }) => listWorkloads({ limit: 1 }, signal),
})

const { data: nodesData, isPending: nodesPending } = useQuery({
  queryKey: nodeKeys.list(),
  queryFn: ({ signal }) => listNodes({}, signal),
})

const { data: containersData, isPending: containersPending } = useQuery({
  queryKey: containerKeys.list(),
  queryFn: ({ signal }) => listContainers({ limit: 500 }, signal),
})

const { data: tasksData } = useQuery({
  queryKey: computed(() => taskKeys.list({ serviceId: refreshTarget.value?.serviceId, limit: 500 })),
  queryFn: ({ signal }) => listTasks({ serviceId: refreshTarget.value?.serviceId, limit: 500 }, signal),
  enabled: computed(() => !!refreshTarget.value),
})

const { data: agentsData, isPending: agentsPending } = useQuery({
  queryKey: agentKeys.list(),
  queryFn: ({ signal }) => listAgents(signal),
})

const { data: auditData, isPending: auditPending, dataUpdatedAt } = useQuery({
  queryKey: auditKeys.list({ limit: 5 }),
  queryFn: ({ signal }) => listAuditEvents({ limit: 5 }, signal),
})

const isLoading = computed(() => servicesPending.value || workloadsPending.value || nodesPending.value
  || containersPending.value || agentsPending.value)

const nodes = computed(() => nodesData.value ?? [])
const services = computed(() => servicesData.value?.items ?? [])
const containers = computed(() => containersData.value?.items ?? [])
const agents = computed(() => agentsData.value ?? [])
const refreshTargetNodeNames = computed(() => {
  if (!refreshTarget.value) return []
  const nodeIds = (tasksData.value?.items ?? [])
    .filter(task => task.serviceId === refreshTarget.value?.serviceId && task.desiredState === 'running')
    .map(task => task.nodeId)
    .filter((nodeId): nodeId is string => !!nodeId)
  return hostnamesOf(nodes.value, [...new Set(nodeIds)])
})

const runningContainers = computed(() => containers.value.filter((c) => c.status === 'running').length)
// Only online counts: a degraded agent is connected but cannot reach Docker (ui/dashboard.md).
const onlineAgents = computed(() => agents.value.filter((a) => a.status === 'online').length)

const recentEvents = computed(() => auditData.value?.events ?? [])

const { data: jobsData, isPending: jobsPending, isError: jobsError } = useQuery({
  queryKey: maintenanceKeys.jobs(),
  queryFn: ({ signal }) => listJobs(signal),
})

const digestRefreshes = computed(
  () => services.value.filter(
    (service) => service.updateState === 'update-available' && !service.flags?.includes('agent-offline'),
  ),
)
// A newer major is an opportunity like the others in this section, and unlike them it is one only
// the deployment can take: the row states that outright and offers no action Runhold could run.
const newMajors = computed(
  () => services.value.filter((service) => service.release?.status === 'major-available'),
)
const pruneJobs = computed(() => (jobsData.value?.items ?? []).filter((job) => job.type === 'prune' && job.enabled))

// What a prune would free, from the reading each node's own agent took. Only nodes that reported
// one *and* could currently be pruned are counted — prune is disabled on an offline agent, so its
// space is not space this row can offer — and the count is named in the row: "across 2 nodes" on a
// four-node cluster is the honest answer, and is a different claim from a total that quietly spans
// whatever happened to be available. An estimate, hence the ≈ — it is the last reading, not a live
// measurement (ui/dashboard.md).
const reclaimable = computed(() => {
  const reporting = nodes.value.filter(
    (node) => node.agentStatus !== 'offline' && typeof node.telemetry?.reclaimableBytes === 'number',
  )

  return {
    nodeCount: reporting.length,
    bytes: reporting.reduce((total, node) => total + (node.telemetry?.reclaimableBytes ?? 0), 0),
  }
})
const maintenancePending = computed(() => servicesPending.value || jobsPending.value || isSessionPending.value)
const maintenanceError = computed(() => servicesError.value || jobsError.value)
const maintenanceCount = computed(
  () => digestRefreshes.value.length + pruneJobs.value.length + newMajors.value.length,
)
const hasMaintenance = computed(() => maintenanceCount.value > 0)

// The one thing this row can do: say how the version is adopted. There is no mutation behind it,
// so it opens the same toast the controller's own release notification shows.
function explainAdoption(service: Service) {
  showReleaseToast({
    imageRef: service.imageRef,
    tag: service.release?.latestMajor,
  })
}

async function confirmRefresh() {
  const service = refreshTarget.value
  if (!service) return
  refreshTarget.value = null
  refreshingIds.value = new Set(refreshingIds.value).add(service.serviceId)
  try {
    await refreshDigest(service.serviceId)
    toast.success(t('toast.workload.digestRefresh.success', { name: service.name }), {
      actionLabel: t('common.action.viewInActivity'),
      actionTo: '/activity',
    })
    void queryClient.invalidateQueries({ queryKey: serviceKeys.all })
    void queryClient.invalidateQueries({ queryKey: auditKeys.all })
  } catch (err) {
    toast.error(errorMessage(err, t('toast.workload.digestRefresh.failed', { name: service.name })))
  } finally {
    const next = new Set(refreshingIds.value)
    next.delete(service.serviceId)
    refreshingIds.value = next
  }
}

const lastChecked = useRelativeTime(() => (dataUpdatedAt.value > 0 ? dataUpdatedAt.value : null))
</script>

<template>
  <div class="dashboard">
    <PageHead :heading="t('dashboard.page.heading')">
      <template #sub>
        {{ t('dashboard.page.sub') }}
        <template v-if="lastChecked">
          {{ t('dashboard.page.lastChecked', { relative: lastChecked }) }}
        </template>
      </template>
    </PageHead>

    <InventoryStrip
      v-if="!isLoading"
      :node-count="nodes.length"
      :workload-count="workloadsData?.total ?? 0"
      :running-containers="runningContainers"
      :total-containers="containers.length"
      :online-agents="onlineAgents"
      :total-agents="agents.length"
    />
    <div
      v-else
      class="inv-skeleton"
    />

    <!-- Problems -->
    <section
      class="dash-section"
      :aria-label="t('dashboard.page.problems')"
    >
      <div class="dash-h">
        <TriangleAlert
          :size="15"
          :stroke-width="1.75"
        />
        <span class="t">{{ t('dashboard.page.problems') }}</span>
        <span
          v-if="problemCount > 0"
          class="count"
        >{{ problemCount }}</span>
      </div>

      <template v-if="problemsPending">
        <div class="card skel-block" />
      </template>
      <!-- Never the all-clear when the feed could not be read: an empty list and an unanswered
           question look identical, and only one of them means nothing is wrong. -->
      <ErrorBanner
        v-else-if="problemsError"
        :message="t('dashboard.page.problemsError.message')"
        :detail="t('dashboard.page.problemsError.detail')"
      />
      <template v-else-if="problems.length === 0">
        <div class="card">
          <EmptyState
            variant="plain"
            :heading="t('dashboard.page.empty.noProblems.heading')"
            :body="t('dashboard.page.empty.noProblems.body')"
          >
            <template #icon>
              <ShieldCheck
                :size="20"
                :stroke-width="1.5"
              />
            </template>
          </EmptyState>
        </div>
      </template>
      <div
        v-else
        class="card card--flush"
      >
        <ProblemRow
          v-for="p in problems"
          :key="p.id"
          :icon="p.icon"
          :severity="p.severity"
          :title="p.title"
          :detail="p.detail"
          :kind="p.kind"
          @click="p.navigate()"
        />
      </div>
    </section>

    <!-- Available maintenance -->
    <section
      class="dash-section"
      :aria-label="t('dashboard.page.availableMaintenance')"
    >
      <div class="dash-h">
        <CalendarClock
          :size="15"
          :stroke-width="1.75"
        />
        <span class="t">{{ t('dashboard.page.availableMaintenance') }}</span>
      </div>
      <div
        v-if="maintenancePending"
        class="card skel-block"
      />
      <ErrorBanner
        v-else-if="maintenanceError"
        :message="t('dashboard.page.maintenance.error.message')"
        :detail="t('dashboard.page.maintenance.error.detail')"
      />
      <div
        v-else-if="hasMaintenance"
        class="card card--flush"
      >
        <div
          v-for="service in digestRefreshes"
          :key="`digest-${service.serviceId}`"
          class="maint-opp"
        >
          <span class="mo-ic mo-ic--update">
            <ArrowDownCircle
              :size="16"
              :stroke-width="1.75"
            />
          </span>
          <span class="mo-main">
            <span class="mo-main__nm">{{ t('dashboard.page.maintenance.digestUpdate.name', { name: service.name }) }}</span>
            <span class="mo-main__dt">{{ t('dashboard.page.maintenance.digestUpdate.description') }}</span>
          </span>
          <button
            v-if="isAdmin"
            class="mo-btn mo-btn--primary"
            :disabled="refreshingIds.has(service.serviceId)"
            @click="refreshTarget = service"
          >
            <RefreshCw
              :size="14"
              :stroke-width="1.75"
            />
            {{ t('dashboard.page.maintenance.digestUpdate.action') }}
          </button>
          <RouterLink
            v-else
            :to="`/workloads/${service.serviceId}`"
            class="mo-btn"
          >
            {{ t('dashboard.page.maintenance.digestUpdate.viewAction') }}
            <ChevronRight
              :size="14"
              :stroke-width="1.75"
            />
          </RouterLink>
        </div>
        <div
          v-for="service in newMajors"
          :key="`major-${service.serviceId}`"
          class="maint-opp"
        >
          <span class="mo-ic mo-ic--neutral">
            <ArrowUpCircle
              :size="16"
              :stroke-width="1.75"
            />
          </span>
          <span class="mo-main">
            <span class="mo-main__nm">{{ t('dashboard.page.maintenance.newMajor.title', {
              name: service.name,
              from: service.release?.runningTag ?? '',
              to: service.release?.latestMajor ?? '',
            }) }}</span>
            <span class="mo-main__dt">{{ t('dashboard.page.maintenance.newMajor.detail') }}</span>
          </span>
          <!-- A ghost button, not a primary one, and it runs nothing: adopting a major means
               changing a declared reference, which is the deployment's change to make. -->
          <button
            class="mo-btn"
            @click="explainAdoption(service)"
          >
            {{ t('dashboard.page.maintenance.newMajor.howToAdopt') }}
            <ArrowUpCircle
              :size="14"
              :stroke-width="1.75"
            />
          </button>
        </div>
        <div
          v-for="job in pruneJobs"
          :key="`prune-${job.name}`"
          class="maint-opp"
        >
          <span class="mo-ic mo-ic--neutral">
            <Trash2
              :size="16"
              :stroke-width="1.75"
            />
          </span>
          <span class="mo-main">
            <span class="mo-main__nm">{{ t('dashboard.page.maintenance.prune.name', { name: job.name }) }}</span>
            <span class="mo-main__dt">{{
              reclaimable.nodeCount > 0
                ? t('dashboard.page.maintenance.prune.reclaimable', {
                  size: formatBytes(reclaimable.bytes),
                  count: reclaimable.nodeCount,
                }, reclaimable.nodeCount)
                : t('dashboard.page.maintenance.prune.description')
            }}</span>
          </span>
          <RouterLink
            :to="`/maintenance/${encodeURIComponent(job.name)}?confirm=dryrun`"
            class="mo-btn"
          >
            {{ t('dashboard.page.maintenance.prune.action') }}
            <ChevronRight
              :size="14"
              :stroke-width="1.75"
            />
          </RouterLink>
        </div>
      </div>
      <div
        v-else
        class="card"
      >
        <EmptyState
          variant="plain"
          :heading="t('dashboard.page.empty.noMaintenance.heading')"
          :body="t('dashboard.page.empty.noMaintenance.body')"
        >
          <template #icon>
            <CalendarClock
              :size="20"
              :stroke-width="1.5"
            />
          </template>
        </EmptyState>
      </div>
    </section>

    <DigestRefreshDialog
      :open="!!refreshTarget"
      :service="refreshTarget"
      :node-names="refreshTargetNodeNames"
      @confirm="confirmRefresh"
      @cancel="refreshTarget = null"
    />

    <!-- Recent activity -->
    <section
      class="dash-section"
      :aria-label="t('dashboard.page.recentActivity')"
    >
      <div class="dash-h">
        <History
          :size="15"
          :stroke-width="1.75"
        />
        <span class="t">{{ t('dashboard.page.recentActivity') }}</span>
        <RouterLink
          to="/activity"
          class="dash-link"
        >
          {{ t('dashboard.page.viewAll') }}
          <ChevronRight
            :size="13"
            :stroke-width="1.75"
          />
        </RouterLink>
      </div>
      <div class="card card--flush">
        <template v-if="auditPending">
          <div class="skel-block" />
        </template>
        <template v-else-if="recentEvents.length">
          <ActivityListHeader compact />
          <ActivityRow
            v-for="event in recentEvents"
            :key="event.operationId"
            :event="event"
            compact
          />
        </template>
        <EmptyState
          v-else
          variant="plain"
          :heading="t('dashboard.page.empty.noActivity.heading')"
          :body="t('dashboard.page.empty.noActivity.body')"
        >
          <template #icon>
            <History :size="20" />
          </template>
        </EmptyState>
      </div>
    </section>
  </div>
</template>

<style scoped>
.dashboard {
  display: flex;
  flex-direction: column;
  gap: 0;
}

.inv-skeleton {
  height: 52px;
  background: var(--surface-1);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
  margin-bottom: var(--space-6);
}

.dash-section {
  margin-bottom: var(--space-6);
}

.dash-h {
  display: flex;
  align-items: center;
  gap: var(--space-2-5);
  margin-bottom: var(--space-3);
  color: var(--fg-subtle);
}

.dash-h .t {
  font-size: var(--text-sm);
  font-weight: var(--weight-bold);
  color: var(--fg);
  letter-spacing: var(--tracking-normal);
}

.count {
  font-family: var(--font-mono);
  font-size: var(--text-micro);
  font-weight: var(--weight-semibold);
  color: var(--danger-fg);
  background: var(--danger-bg);
  border: 1px solid var(--danger-border);
  padding: 0 var(--space-2);
  height: 18px;
  display: inline-flex;
  align-items: center;
  border-radius: var(--radius-full);
}

.dash-link {
  margin-left: auto;
  display: inline-flex;
  align-items: center;
  gap: var(--space-1);
  font-size: var(--text-caption);
  font-weight: var(--weight-semibold);
  color: var(--fg-subtle);
  background: none;
  border: none;
  text-decoration: none;
  cursor: pointer;
}

.dash-link:hover {
  color: var(--primary);
}

.card {
  background: var(--surface-2);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
  padding: var(--space-5);
}

.card--flush {
  padding: 0;
  overflow: hidden;
}

.skel-block {
  height: 80px;
  background: var(--surface-2);
  border-radius: var(--radius-lg);
}

.maint-opp {
  display: flex;
  align-items: center;
  gap: var(--space-3-5);
  padding: var(--space-3-5) var(--space-4);
}

.maint-opp + .maint-opp {
  border-top: 1px solid var(--border-subtle);
}

.mo-ic {
  width: 32px;
  height: 32px;
  flex: none;
  border-radius: var(--radius-md);
  display: flex;
  align-items: center;
  justify-content: center;
}

.mo-ic--neutral {
  background: var(--surface-3);
  color: var(--fg-subtle);
  border: 1px solid var(--border-subtle);
}

.mo-ic--update {
  background: var(--info-bg);
  color: var(--info-fg);
  border: 1px solid var(--info-border);
}

.mo-main {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: var(--space-0-5);
  min-width: 0;
}

.mo-main__nm {
  font-size: var(--text-base);
  font-weight: var(--weight-semibold);
  color: var(--fg);
}

.mo-main__dt {
  font-size: var(--text-caption);
  color: var(--fg-subtle);
}

.mo-btn {
  display: inline-flex;
  align-items: center;
  gap: var(--space-2);
  height: 28px;
  padding: 0 var(--space-2-5);
  border: 1px solid transparent;
  border-radius: var(--radius-md);
  font-size: var(--text-caption);
  font-weight: var(--weight-semibold);
  color: var(--fg-muted);
  background: transparent;
  text-decoration: none;
  white-space: nowrap;
  flex-shrink: 0;
  cursor: pointer;
  transition:
    background var(--dur-fast) var(--ease-out),
    border-color var(--dur-fast) var(--ease-out);
}

.mo-btn:hover {
  background: var(--surface-3);
  color: var(--fg);
}

.mo-btn:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.mo-btn--primary {
  color: var(--primary-foreground);
  background: var(--primary);
}

.mo-btn--primary:hover {
  color: var(--primary-foreground);
  background: color-mix(in oklch, var(--primary) 90%, var(--fg));
}
</style>
