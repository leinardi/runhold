<script setup lang="ts">
import { ref, computed } from 'vue'
import { useRoute } from 'vue-router'
import { useQuery } from '@tanstack/vue-query'
import { ArrowLeft, Search } from '@lucide/vue'
import { queryKeys } from '@/composables/useQueryKeys'
import { getNode, inspectNode } from '@/api/nodes'
import { listTasks } from '@/api/tasks'
import { listAuditEvents } from '@/api/audit'
import AgentPill from '@/components/AgentPill.vue'
import ActivityRow from '@/components/ActivityRow.vue'
import InspectDrawer from '@/components/InspectDrawer.vue'
import SkeletonCard from '@/components/SkeletonCard.vue'

const route = useRoute()
const nodeId = computed(() => route.params['nodeId'] as string)

const showInspect = ref(false)
const inspectData = ref<Record<string, unknown> | null>(null)
const inspectLoading = ref(false)

const { data: node, isPending: nodePending } = useQuery({
  queryKey: computed(() => queryKeys.node(nodeId.value)),
  queryFn: () => getNode(nodeId.value),
})

const { data: tasksData, isPending: tasksPending } = useQuery({
  queryKey: computed(() => queryKeys.tasks({ nodeId: nodeId.value })),
  queryFn: () => listTasks({ nodeId: nodeId.value, limit: 50 }),
})

const { data: auditData, isPending: auditPending } = useQuery({
  queryKey: computed(() => queryKeys.audit({ targetId: nodeId.value, limit: 10 })),
  queryFn: () => listAuditEvents({ targetId: nodeId.value, limit: 10 }),
})

function formatBytes(bytes: number | null | undefined): string {
  if (!bytes) return '—'
  return `${(bytes / 1_073_741_824).toFixed(1)} GB`
}

function formatDate(dateStr: string | null | undefined): string {
  if (!dateStr) return '—'
  return new Date(dateStr).toLocaleString()
}

async function openInspect() {
  showInspect.value = true
  inspectLoading.value = true
  try {
    inspectData.value = await inspectNode(nodeId.value)
  } catch (err) {
    console.error('inspect node failed', err)
    inspectData.value = null
  } finally {
    inspectLoading.value = false
  }
}
</script>

<template>
  <div class="detail">
    <header class="detail__header">
      <RouterLink
        to="/nodes"
        class="detail__back"
      >
        <ArrowLeft
          :size="16"
          :stroke-width="1.75"
        />
        Nodes
      </RouterLink>

      <template v-if="nodePending">
        <div class="detail__title-skeleton" />
      </template>
      <template v-else-if="node">
        <div class="detail__title-row">
          <h1 class="detail__title">
            {{ node.hostname }}
          </h1>
          <AgentPill
            v-if="node.agentStatus"
            :status="node.agentStatus"
          />
          <span
            v-if="node.managerStatus === 'leader'"
            class="detail__leader"
          >Leader</span>
        </div>
        <p class="detail__subtitle">
          {{ node.nodeId }}
        </p>
      </template>

      <div class="detail__actions">
        <button
          class="detail__btn"
          @click="openInspect"
        >
          <Search
            :size="14"
            :stroke-width="1.75"
          />
          Inspect
        </button>
      </div>
    </header>

    <!-- Summary tiles -->
    <div class="nd-grid">
      <div class="nd-tile">
        <span class="nd-tile__label">Agent</span>
        <span class="nd-tile__value">{{ node?.agentStatus ?? 'Not enrolled' }}</span>
      </div>
      <div class="nd-tile">
        <span class="nd-tile__label">Docker engine</span>
        <span class="nd-tile__value">{{ node?.engineVersion ?? '—' }}</span>
      </div>
      <div class="nd-tile">
        <span class="nd-tile__label">Swarm role</span>
        <span class="nd-tile__value">{{ node?.role ?? '—' }}</span>
      </div>
      <div class="nd-tile">
        <span class="nd-tile__label">Memory</span>
        <span class="nd-tile__value">{{ formatBytes(node?.memBytes) }}</span>
      </div>
    </div>

    <div class="detail-grid">
      <div class="detail-grid__main">
        <!-- Tasks on this node -->
        <section class="card">
          <h2 class="card__title">
            Workloads on this node
          </h2>
          <template v-if="tasksPending">
            <SkeletonCard :rows="3" />
          </template>
          <template v-else-if="tasksData?.items.length">
            <div class="tasks-table">
              <div class="tasks-table__header">
                <span>Service</span>
                <span>State</span>
                <span>Started</span>
              </div>
              <div
                v-for="task in tasksData.items"
                :key="task.taskId"
                class="tasks-table__row"
              >
                <RouterLink
                  :to="`/workloads/${task.serviceId}`"
                  class="tasks-table__cell tasks-table__cell--link"
                >
                  {{ task.serviceId.slice(0, 12) }}
                </RouterLink>
                <span class="tasks-table__cell">{{ task.currentState }}</span>
                <span class="tasks-table__cell tasks-table__cell--mono">{{ formatDate(task.startedAt) }}</span>
              </div>
            </div>
          </template>
          <p
            v-else
            class="card__empty"
          >
            No tasks on this node.
          </p>
        </section>

        <!-- Prune preview stub -->
        <section class="card">
          <h2 class="card__title">
            Prune preview
          </h2>
          <p class="card__empty">
            Prune scheduling coming in a future release.
          </p>
        </section>
      </div>

      <aside class="detail-grid__sidebar">
        <section class="card">
          <h2 class="card__title">
            Node info
          </h2>
          <dl class="info-list">
            <dt>Status</dt>
            <dd>{{ node?.status ?? '—' }}</dd>
            <dt>Availability</dt>
            <dd>{{ node?.availability ?? '—' }}</dd>
            <dt>OS</dt>
            <dd>{{ node?.os ?? '—' }}</dd>
            <dt>Arch</dt>
            <dd>{{ node?.arch ?? '—' }}</dd>
            <dt>CPUs</dt>
            <dd>{{ node?.cpuCount ?? '—' }}</dd>
            <dt>Address</dt>
            <dd>{{ node?.addr ?? '—' }}</dd>
            <dt>Last seen</dt>
            <dd>{{ formatDate(node?.lastSeenAt) }}</dd>
          </dl>
        </section>

        <section class="card">
          <h2 class="card__title">
            Recent events
          </h2>
          <template v-if="auditPending">
            <SkeletonCard :rows="3" />
          </template>
          <div
            v-else-if="auditData?.events.length"
            class="activity-list"
          >
            <ActivityRow
              v-for="event in auditData.events"
              :key="event.operationId"
              :event="event"
            />
          </div>
          <p
            v-else
            class="card__empty"
          >
            No events.
          </p>
        </section>
      </aside>
    </div>

    <InspectDrawer
      :open="showInspect"
      :title="node?.hostname ?? nodeId"
      :data="inspectData"
      :loading="inspectLoading"
      @close="showInspect = false"
    />
  </div>
</template>

<style scoped>
.detail {
  display: flex;
  flex-direction: column;
  gap: var(--space-5);
}

.detail__back {
  display: inline-flex;
  align-items: center;
  gap: var(--space-2);
  font-size: var(--text-sm);
  color: var(--fg-muted);
  text-decoration: none;
  margin-bottom: var(--space-1);
}

.detail__back:hover { color: var(--fg); }

.detail__header {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
}

.detail__title-row {
  display: flex;
  align-items: center;
  gap: var(--space-3);
  flex-wrap: wrap;
}

.detail__title {
  font-size: var(--text-2xl);
  font-weight: 700;
  color: var(--fg);
  margin: 0;
}

.detail__title-skeleton {
  height: 32px;
  width: 200px;
  background: var(--surface-3);
  border-radius: var(--radius-md);
}

.detail__leader {
  font-size: 10px;
  font-weight: 700;
  letter-spacing: 0.05em;
  background: var(--primary-bg);
  border: 1px solid var(--primary-border);
  color: var(--primary);
  border-radius: var(--radius-xs);
  padding: 2px 6px;
}

.detail__subtitle {
  font-family: var(--font-mono);
  font-size: var(--text-sm);
  color: var(--fg-muted);
  margin: 0;
}

.detail__actions {
  display: flex;
  gap: var(--space-2);
}

.detail__btn {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: var(--text-sm);
  font-weight: 500;
  padding: 7px 14px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-default);
  background: var(--surface-3);
  color: var(--fg-muted);
  cursor: pointer;
  transition: background var(--dur-fast) var(--ease-out), color var(--dur-fast) var(--ease-out);
}

.detail__btn:hover { background: var(--surface-2); color: var(--fg); }

.nd-grid {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: var(--space-4);
}

.nd-tile {
  background: var(--surface-1);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
  padding: var(--space-4);
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
}

.nd-tile__label {
  font-size: var(--text-xs);
  color: var(--fg-faint);
  text-transform: uppercase;
  letter-spacing: 0.04em;
}

.nd-tile__value {
  font-size: var(--text-base);
  font-weight: 600;
  color: var(--fg);
  text-transform: capitalize;
}

.detail-grid {
  display: grid;
  grid-template-columns: 1fr 320px;
  gap: var(--space-5);
  align-items: start;
}

.detail-grid__main,
.detail-grid__sidebar {
  display: flex;
  flex-direction: column;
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

.card__title { font-size: var(--text-base); font-weight: 600; color: var(--fg); margin: 0; }
.card__empty { font-size: var(--text-sm); color: var(--fg-muted); margin: 0; }

.tasks-table {
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
  overflow: hidden;
}

.tasks-table__header,
.tasks-table__row {
  display: grid;
  grid-template-columns: 1fr 1fr 1fr;
  gap: var(--space-3);
  padding: 10px var(--space-4);
  align-items: center;
}

.tasks-table__header {
  font-size: var(--text-xs);
  font-weight: 600;
  color: var(--fg-faint);
  text-transform: uppercase;
  letter-spacing: 0.04em;
  border-bottom: 1px solid var(--border-subtle);
}

.tasks-table__row {
  font-size: var(--text-sm);
  border-bottom: 1px solid var(--border-subtle);
}

.tasks-table__row:last-child { border-bottom: none; }

.tasks-table__cell--mono { font-family: var(--font-mono); font-size: var(--text-xs); }
.tasks-table__cell--link { color: var(--primary); text-decoration: none; }
.tasks-table__cell--link:hover { text-decoration: underline; }

.activity-list { border: 1px solid var(--border-subtle); border-radius: var(--radius-md); overflow: hidden; }

.info-list {
  display: grid;
  grid-template-columns: auto 1fr;
  gap: 6px var(--space-4);
  margin: 0;
  font-size: var(--text-sm);
}

.info-list dt { color: var(--fg-faint); white-space: nowrap; }
.info-list dd { color: var(--fg); margin: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }

@media (max-width: 1024px) {
  .nd-grid { grid-template-columns: repeat(2, 1fr); }
  .detail-grid { grid-template-columns: 1fr; }
}
</style>
