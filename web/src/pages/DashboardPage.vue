<script setup lang="ts">
import { computed } from 'vue'
import { useQuery } from '@tanstack/vue-query'
import { AlertTriangle } from '@lucide/vue'
import { queryKeys } from '@/composables/useQueryKeys'
import { listServices } from '@/api/services'
import { listNodes } from '@/api/nodes'
import { listContainers } from '@/api/containers'
import { listAgents } from '@/api/agents'
import { listAuditEvents } from '@/api/audit'
import ActivityRow from '@/components/ActivityRow.vue'
import SkeletonCard from '@/components/SkeletonCard.vue'
import EmptyState from '@/components/EmptyState.vue'

const { data: servicesData, isPending: servicesPending } = useQuery({
  queryKey: queryKeys.services(),
  queryFn: () => listServices({ limit: 100 }),
})

const { data: nodesData, isPending: nodesPending } = useQuery({
  queryKey: queryKeys.nodes(),
  queryFn: () => listNodes(),
})

const { data: containersData, isPending: containersPending } = useQuery({
  queryKey: queryKeys.containers(),
  queryFn: () => listContainers({ limit: 100 }),
})

const { data: agentsData, isPending: agentsPending } = useQuery({
  queryKey: queryKeys.agents(),
  queryFn: () => listAgents(),
})

const { data: auditData, isPending: auditPending } = useQuery({
  queryKey: queryKeys.audit({ limit: 5 }),
  queryFn: () => listAuditEvents({ limit: 5 }),
})

const isLoading = computed(
  () => servicesPending.value || nodesPending.value || containersPending.value || agentsPending.value,
)

const serviceCount = computed(() => servicesData.value?.services.length ?? 0)
const nodeCount = computed(() => nodesData.value?.nodes.length ?? 0)

const runningContainerCount = computed(
  () => containersData.value?.containers.filter((c) => c.status === 'running').length ?? 0,
)

const onlineAgentCount = computed(
  () => agentsData.value?.agents.filter((a) => a.status === 'online').length ?? 0,
)

const failedContainers = computed(() =>
  containersData.value?.containers.filter((c) => c.health_status === 'unhealthy') ?? [],
)

const offlineAgents = computed(() => agentsData.value?.agents.filter((a) => a.status === 'offline') ?? [])

const hasProblems = computed(
  () => failedContainers.value.length > 0 || offlineAgents.value.length > 0,
)

const recentEvents = computed(() => auditData.value?.events ?? [])
</script>

<template>
  <div class="dashboard">
    <header class="dashboard__header">
      <h1 class="dashboard__title">
        Dashboard
      </h1>
    </header>

    <!-- Inventory strip -->
    <div class="dashboard__strip">
      <template v-if="isLoading">
        <div
          v-for="i in 4"
          :key="i"
          class="strip-card strip-card--skeleton"
        />
      </template>
      <template v-else>
        <RouterLink
          to="/workloads"
          class="strip-card"
        >
          <span class="strip-card__value">{{ serviceCount }}</span>
          <span class="strip-card__label">Services</span>
        </RouterLink>
        <RouterLink
          to="/nodes"
          class="strip-card"
        >
          <span class="strip-card__value">{{ nodeCount }}</span>
          <span class="strip-card__label">Nodes</span>
        </RouterLink>
        <RouterLink
          to="/containers"
          class="strip-card"
        >
          <span class="strip-card__value">{{ runningContainerCount }}</span>
          <span class="strip-card__label">Running containers</span>
        </RouterLink>
        <div class="strip-card strip-card--no-link">
          <span class="strip-card__value">{{ onlineAgentCount }}</span>
          <span class="strip-card__label">Online agents</span>
        </div>
      </template>
    </div>

    <div class="dashboard__grid">
      <!-- Problems card -->
      <section class="card">
        <h2 class="card__title">
          <AlertTriangle
            :size="16"
            :stroke-width="1.75"
            aria-hidden="true"
          />
          Problems
        </h2>
        <template v-if="isLoading">
          <SkeletonCard :rows="2" />
        </template>
        <template v-else-if="hasProblems">
          <div class="problems-list">
            <RouterLink
              v-for="c in failedContainers"
              :key="c.container_id"
              :to="`/containers/${c.container_id}`"
              class="problem-row"
            >
              <span class="problem-row__type">Unhealthy container</span>
              <span class="problem-row__name">{{ c.name }}</span>
            </RouterLink>
            <RouterLink
              v-for="a in offlineAgents"
              :key="a.agent_id"
              to="/nodes"
              class="problem-row"
            >
              <span class="problem-row__type">Offline agent</span>
              <span class="problem-row__name">{{ a.hostname }}</span>
            </RouterLink>
          </div>
        </template>
        <EmptyState
          v-else
          heading="No problems detected"
          body="All services, containers, and agents are healthy."
        />
      </section>

      <!-- Maintenance card -->
      <section class="card">
        <h2 class="card__title">
          Maintenance
        </h2>
        <EmptyState
          heading="No maintenance jobs"
          body="Maintenance scheduling coming in a future release."
        />
      </section>

      <!-- Recent Activity -->
      <section class="card card--full">
        <header class="card__header">
          <h2 class="card__title">
            Recent Activity
          </h2>
          <RouterLink
            to="/activity"
            class="card__link"
          >
            View all
          </RouterLink>
        </header>
        <template v-if="auditPending">
          <SkeletonCard :rows="5" />
        </template>
        <template v-else-if="recentEvents.length">
          <div class="activity-list">
            <ActivityRow
              v-for="event in recentEvents"
              :key="event.operationId"
              :event="event"
            />
          </div>
        </template>
        <EmptyState
          v-else
          heading="No recent activity"
          body="Audit events will appear here as actions are performed."
        />
      </section>
    </div>
  </div>
</template>

<style scoped>
.dashboard {
  display: flex;
  flex-direction: column;
  gap: var(--space-6);
}

.dashboard__header {
  display: flex;
  align-items: center;
  gap: var(--space-3);
}

.dashboard__title {
  font-size: var(--text-2xl);
  font-weight: 700;
  color: var(--fg);
  margin: 0;
}

.dashboard__strip {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: var(--space-4);
}

.strip-card {
  background: var(--surface-1);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
  padding: var(--space-4) var(--space-5);
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
  text-decoration: none;
  transition: border-color var(--dur-fast) var(--ease-out);
}

.strip-card:not(.strip-card--no-link):hover {
  border-color: var(--border-default);
}

.strip-card--skeleton {
  height: 80px;
  background: var(--surface-2);
  animation: shimmer 1.4s var(--ease-out) infinite;
}

.strip-card__value {
  font-size: var(--text-3xl, 2rem);
  font-weight: 700;
  color: var(--fg);
  line-height: 1;
}

.strip-card__label {
  font-size: var(--text-sm);
  color: var(--fg-muted);
}

.dashboard__grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: var(--space-4);
}

.card {
  background: var(--surface-1);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
  padding: var(--space-5);
  display: flex;
  flex-direction: column;
  gap: var(--space-4);
}

.card--full {
  grid-column: 1 / -1;
}

.card__header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.card__title {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  font-size: var(--text-base);
  font-weight: 600;
  color: var(--fg);
  margin: 0;
}

.card__link {
  font-size: var(--text-sm);
  color: var(--primary);
  text-decoration: none;
}

.card__link:hover {
  text-decoration: underline;
}

.problems-list {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.problem-row {
  display: flex;
  align-items: center;
  gap: var(--space-3);
  padding: 8px var(--space-3);
  border-radius: var(--radius-md);
  text-decoration: none;
  transition: background var(--dur-fast) var(--ease-out);
}

.problem-row:hover {
  background: var(--surface-3);
}

.problem-row__type {
  font-size: var(--text-xs);
  color: var(--warn);
  background: var(--warn-bg);
  border: 1px solid var(--warn-border);
  border-radius: var(--radius-xs);
  padding: 1px 6px;
  white-space: nowrap;
}

.problem-row__name {
  font-size: var(--text-sm);
  color: var(--fg);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.activity-list {
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
  overflow: hidden;
}

@keyframes shimmer {
  0% { background-position: 200% 0; }
  100% { background-position: -200% 0; }
}

@media (max-width: 1024px) {
  .dashboard__strip {
    grid-template-columns: repeat(2, 1fr);
  }

  .dashboard__grid {
    grid-template-columns: 1fr;
  }
}

@media (max-width: 768px) {
  .dashboard__strip {
    grid-template-columns: repeat(2, 1fr);
  }
}
</style>
