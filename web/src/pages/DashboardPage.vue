<script setup lang="ts">
import { computed } from 'vue'
import { useQuery } from '@tanstack/vue-query'
import { CalendarClock, ChevronRight, History, ShieldCheck, Trash2, TriangleAlert } from '@lucide/vue'
import { queryKeys } from '@/composables/useQueryKeys'
import { listNodes } from '@/api/nodes'
import { listContainers } from '@/api/containers'
import { listAgents } from '@/api/agents'
import { listServices } from '@/api/services'
import { listAuditEvents } from '@/api/audit'
import { useProblems } from '@/composables/useProblems'
import { formatRelative } from '@/composables/useTimeFormat'
import InventoryStrip from '@/components/InventoryStrip.vue'
import ProblemRow from '@/components/ProblemRow.vue'
import ActivityListHeader from '@/components/ActivityListHeader.vue'
import ActivityRow from '@/components/ActivityRow.vue'
import EmptyState from '@/components/EmptyState.vue'

const { problems } = useProblems()

const { data: servicesData, isPending: servicesPending } = useQuery({
  queryKey: queryKeys.services(),
  queryFn: () => listServices({ limit: 200 }),
})

const { data: nodesData, isPending: nodesPending } = useQuery({
  queryKey: queryKeys.nodes(),
  queryFn: () => listNodes(),
})

const { data: containersData, isPending: containersPending } = useQuery({
  queryKey: queryKeys.containers(),
  queryFn: () => listContainers({ limit: 500 }),
})

const { data: agentsData, isPending: agentsPending } = useQuery({
  queryKey: queryKeys.agents(),
  queryFn: () => listAgents(),
})

const { data: auditData, isPending: auditPending, dataUpdatedAt } = useQuery({
  queryKey: queryKeys.audit({ limit: 5 }),
  queryFn: () => listAuditEvents({ limit: 5 }),
})

const isLoading = computed(
  () => servicesPending.value || nodesPending.value || containersPending.value || agentsPending.value,
)

const nodes = computed(() => nodesData.value ?? [])
const services = computed(() => servicesData.value?.items ?? [])
const containers = computed(() => containersData.value?.items ?? [])
const agents = computed(() => agentsData.value ?? [])

const runningContainers = computed(() => containers.value.filter((c) => c.status === 'running').length)
const onlineAgents = computed(() => agents.value.filter((a) => a.status === 'online').length)

const recentEvents = computed(() => auditData.value?.events ?? [])

const lastChecked = computed(() =>
  dataUpdatedAt.value > 0 ? formatRelative(dataUpdatedAt.value) : null,
)
</script>

<template>
  <div class="dashboard">
    <div class="page-head">
      <div>
        <h1>Dashboard</h1>
        <div class="sub">
          What needs your attention
          <template v-if="lastChecked">
            · last checked {{ lastChecked }}
          </template>
        </div>
      </div>
    </div>

    <InventoryStrip
      v-if="!isLoading"
      :node-count="nodes.length"
      :workload-count="services.length"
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
      aria-label="Problems"
    >
      <div class="dash-h">
        <TriangleAlert
          :size="15"
          :stroke-width="1.75"
        />
        <span class="t">Problems</span>
        <span
          v-if="problems.length > 0"
          class="count"
        >{{ problems.length }}</span>
      </div>

      <template v-if="isLoading">
        <div class="card skel-block" />
      </template>
      <template v-else-if="problems.length === 0">
        <div class="card">
          <EmptyState
            heading="Nothing needs your attention."
            body="No failed tasks, rollbacks, offline agents, or disk pressure across the cluster."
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
          v-for="(p, i) in problems"
          :key="i"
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
      aria-label="Available maintenance"
    >
      <div class="dash-h">
        <CalendarClock
          :size="15"
          :stroke-width="1.75"
        />
        <span class="t">Available maintenance</span>
      </div>
      <div class="card card--flush">
        <div class="maint-opp">
          <span class="mo-ic mo-ic--neutral">
            <Trash2
              :size="16"
              :stroke-width="1.75"
            />
          </span>
          <span class="mo-main">
            <span class="mo-main__nm">Prune reclaimable space</span>
            <span class="mo-main__dt">Stopped containers, dangling images, and build cache. Running resources are never touched.</span>
          </span>
          <RouterLink
            to="/maintenance"
            class="mo-btn"
          >
            Preview &amp; run prune
            <ChevronRight
              :size="14"
              :stroke-width="1.75"
            />
          </RouterLink>
        </div>
      </div>
    </section>

    <!-- Recent activity -->
    <section
      class="dash-section"
      aria-label="Recent activity"
    >
      <div class="dash-h">
        <History
          :size="15"
          :stroke-width="1.75"
        />
        <span class="t">Recent activity</span>
        <RouterLink
          to="/activity"
          class="dash-link"
        >
          View all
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
          heading="No recent activity."
          body="Audit events will appear here as actions are performed."
        />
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

.page-head {
  margin-bottom: 20px;
  line-height: normal;
}

.page-head h1 {
  font-size: 24px;
  font-weight: 600;
  color: var(--fg);
  margin: 0;
  letter-spacing: -0.01em;
}

.sub {
  font-size: 13px;
  color: var(--fg-subtle);
}

.inv-skeleton {
  height: 52px;
  background: var(--surface-1);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
  margin-bottom: 22px;
}

.dash-section {
  margin-bottom: 26px;
}

.dash-h {
  display: flex;
  align-items: center;
  gap: 9px;
  margin-bottom: 11px;
  color: var(--fg-subtle);
}

.dash-h .t {
  font-size: 13px;
  font-weight: 700;
  color: var(--fg);
  letter-spacing: -0.005em;
}

.count {
  font-family: var(--font-mono);
  font-size: 11px;
  font-weight: 600;
  color: var(--danger-fg);
  background: var(--danger-bg);
  border: 1px solid var(--danger-border);
  padding: 0 7px;
  height: 18px;
  display: inline-flex;
  align-items: center;
  border-radius: var(--radius-full);
}

.dash-link {
  margin-left: auto;
  display: inline-flex;
  align-items: center;
  gap: 3px;
  font-size: 12px;
  font-weight: 600;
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

/* maint-opp inline (only one row here) */
.maint-opp {
  display: flex;
  align-items: center;
  gap: 13px;
  padding: 13px 15px;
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

.mo-main {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.mo-main__nm {
  font-size: 13.5px;
  font-weight: 600;
  color: var(--fg);
}

.mo-main__dt {
  font-size: 12px;
  color: var(--fg-subtle);
}

.mo-btn {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  height: 28px;
  padding: 0 10px;
  border: 1px solid transparent;
  border-radius: var(--radius-md);
  font-size: 12.5px;
  font-weight: 600;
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
</style>
