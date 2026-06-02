<script setup lang="ts">
import { ref, computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useQuery, useQueryClient } from '@tanstack/vue-query'
import { ArrowLeft, RotateCcw, Trash2, Search } from '@lucide/vue'
import { queryKeys } from '@/composables/useQueryKeys'
import { getService, inspectService } from '@/api/services'
import { listTasks } from '@/api/tasks'
import { listAuditEvents } from '@/api/audit'
import { restartService, deleteService } from '@/api/mutations'
import { useToast } from '@/composables/useToast'
import StatusBadge from '@/components/StatusBadge.vue'
import ActivityRow from '@/components/ActivityRow.vue'
import ConfirmDangerDialog from '@/components/ConfirmDangerDialog.vue'
import InspectDrawer from '@/components/InspectDrawer.vue'
import SkeletonCard from '@/components/SkeletonCard.vue'

const route = useRoute()
const router = useRouter()
const queryClient = useQueryClient()
const toast = useToast()
const serviceId = computed(() => route.params['workloadId'] as string)

const showRestartConfirm = ref(false)
const showRemoveConfirm = ref(false)
const showInspect = ref(false)
const inspectData = ref<Record<string, unknown> | null>(null)
const inspectLoading = ref(false)
const actionPending = ref(false)

const { data: service, isPending: servicePending } = useQuery({
  queryKey: computed(() => queryKeys.service(serviceId.value)),
  queryFn: () => getService(serviceId.value),
})

const { data: tasksData, isPending: tasksPending } = useQuery({
  queryKey: computed(() => queryKeys.tasks({ service_id: serviceId.value })),
  queryFn: () => listTasks({ service_id: serviceId.value, limit: 50 }),
})

const { data: auditData, isPending: auditPending } = useQuery({
  queryKey: computed(() => queryKeys.audit({ target_id: serviceId.value, limit: 10 })),
  queryFn: () => listAuditEvents({ target_id: serviceId.value, limit: 10 }),
})

const isProtected = computed(() => service.value?.labels?.['driftlock.protect'] === 'true')

const serviceStatus = computed(() => {
  if (!service.value) return 'pending' as const
  const running = service.value.replicas_running ?? 0
  const desired = service.value.replicas_desired ?? 0
  if (running === 0 && desired > 0) return 'failed' as const
  if (running < desired) return 'restarting' as const
  return 'running' as const
})

type TaskState = 'running' | 'failed' | 'pending' | 'paused' | 'shutdown' | 'starting' | 'restarting' | 'complete'

function toTaskState(s: string): TaskState {
  const valid: TaskState[] = ['running', 'failed', 'pending', 'paused', 'shutdown', 'starting', 'restarting', 'complete']
  return valid.includes(s as TaskState) ? (s as TaskState) : 'pending'
}

function formatDate(dateStr: string | null | undefined): string {
  if (!dateStr) return '—'
  return new Date(dateStr).toLocaleString()
}

async function handleRestart() {
  showRestartConfirm.value = false
  actionPending.value = true
  try {
    await restartService(serviceId.value)
    toast.success(`Restarting ${service.value?.name ?? serviceId.value}`, {
      actionLabel: 'View in activity',
      actionTo: '/activity',
    })
    void queryClient.invalidateQueries({ queryKey: queryKeys.service(serviceId.value) })
    void queryClient.invalidateQueries({ queryKey: queryKeys.audit() })
  } catch {
    toast.error('Failed to restart service')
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
  } catch {
    toast.error('Failed to remove service')
  } finally {
    actionPending.value = false
  }
}

async function openInspect() {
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
</script>

<template>
  <div class="detail">
    <header class="detail__header">
      <RouterLink
        to="/workloads"
        class="detail__back"
      >
        <ArrowLeft
          :size="16"
          :stroke-width="1.75"
        />
        Workloads
      </RouterLink>

      <template v-if="servicePending">
        <div class="detail__title-skeleton" />
      </template>
      <template v-else-if="service">
        <div class="detail__title-row">
          <h1 class="detail__title">
            {{ service.name }}
          </h1>
          <StatusBadge :status="serviceStatus" />
        </div>
        <p class="detail__subtitle">
          {{ service.image_ref }}
        </p>
      </template>

      <div class="detail__actions">
        <button
          class="detail__btn"
          :disabled="actionPending"
          @click="showRestartConfirm = true"
        >
          <RotateCcw
            :size="14"
            :stroke-width="1.75"
          />
          Restart
        </button>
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
        <button
          class="detail__btn detail__btn--danger"
          :disabled="actionPending"
          @click="showRemoveConfirm = true"
        >
          <Trash2
            :size="14"
            :stroke-width="1.75"
          />
          Remove
        </button>
      </div>
    </header>

    <div class="detail-grid">
      <div class="detail-grid__main">
        <section class="card">
          <h2 class="card__title">
            Instances
          </h2>
          <template v-if="tasksPending">
            <SkeletonCard :rows="3" />
          </template>
          <template v-else-if="tasksData?.tasks.length">
            <div class="tasks-table">
              <div class="tasks-table__header">
                <span>Node</span>
                <span>State</span>
                <span>Started</span>
                <span>Container</span>
              </div>
              <div
                v-for="task in tasksData.tasks"
                :key="task.task_id"
                class="tasks-table__row"
              >
                <span class="tasks-table__cell">{{ task.node_id ?? '—' }}</span>
                <span class="tasks-table__cell">
                  <StatusBadge :status="toTaskState(task.current_state)" />
                </span>
                <span class="tasks-table__cell tasks-table__cell--mono">
                  {{ formatDate(task.started_at) }}
                </span>
                <span class="tasks-table__cell tasks-table__cell--mono tasks-table__cell--truncate">
                  {{ task.container_id ? task.container_id.slice(0, 12) : '—' }}
                </span>
              </div>
            </div>
          </template>
          <p
            v-else
            class="card__empty"
          >
            No tasks found.
          </p>
        </section>

        <section class="card">
          <h2 class="card__title">
            Timeline
          </h2>
          <template v-if="auditPending">
            <SkeletonCard :rows="4" />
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
            No activity yet.
          </p>
        </section>
      </div>

      <aside class="detail-grid__sidebar">
        <section class="card">
          <h2 class="card__title">
            Image &amp; Update
          </h2>
          <dl class="info-list">
            <dt>Image ref</dt>
            <dd class="info-list__mono">
              {{ service?.image_ref ?? '—' }}
            </dd>
            <dt>Digest</dt>
            <dd class="info-list__mono">
              {{ service?.image_digest ?? 'Not resolved' }}
            </dd>
          </dl>
        </section>

        <section class="card">
          <h2 class="card__title">
            Runtime
          </h2>
          <dl class="info-list">
            <dt>Mode</dt>
            <dd>{{ service?.mode ?? '—' }}</dd>
            <dt>Replicas desired</dt>
            <dd>{{ service?.replicas_desired ?? '—' }}</dd>
            <dt>Replicas running</dt>
            <dd>{{ service?.replicas_running ?? '—' }}</dd>
            <dt>Stack</dt>
            <dd>{{ service?.stack_name ?? 'None' }}</dd>
            <dt>Update state</dt>
            <dd>{{ service?.update_state ?? 'idle' }}</dd>
            <dt>Last collected</dt>
            <dd>{{ formatDate(service?.collected_at) }}</dd>
          </dl>
        </section>
      </aside>
    </div>

    <ConfirmDangerDialog
      :open="showRestartConfirm"
      title="Restart service"
      :description="`Force-recreate all tasks for '${service?.name}'?`"
      confirm-label="Restart"
      :protected="false"
      @confirm="handleRestart"
      @cancel="showRestartConfirm = false"
    />

    <ConfirmDangerDialog
      :open="showRemoveConfirm"
      title="Remove service"
      :description="`Permanently remove '${service?.name}'?`"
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
  width: 240px;
  background: var(--surface-3);
  border-radius: var(--radius-md);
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
  flex-wrap: wrap;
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
  transition:
    background var(--dur-fast) var(--ease-out),
    color var(--dur-fast) var(--ease-out);
}

.detail__btn:hover:not(:disabled) {
  background: var(--surface-2);
  color: var(--fg);
}

.detail__btn:disabled { opacity: 0.5; cursor: not-allowed; }

.detail__btn--danger:hover:not(:disabled) {
  background: var(--danger-bg);
  border-color: var(--danger-border);
  color: var(--danger);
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

.card__title {
  font-size: var(--text-base);
  font-weight: 600;
  color: var(--fg);
  margin: 0;
}

.card__empty {
  font-size: var(--text-sm);
  color: var(--fg-muted);
  margin: 0;
}

.tasks-table {
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
  overflow: hidden;
}

.tasks-table__header,
.tasks-table__row {
  display: grid;
  grid-template-columns: 1fr 1fr 1fr 1fr;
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

.tasks-table__cell--mono {
  font-family: var(--font-mono);
  font-size: var(--text-xs);
}

.tasks-table__cell--truncate {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.activity-list {
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
  overflow: hidden;
}

.info-list {
  display: grid;
  grid-template-columns: auto 1fr;
  gap: 6px var(--space-4);
  margin: 0;
  font-size: var(--text-sm);
}

.info-list dt { color: var(--fg-faint); white-space: nowrap; }
.info-list dd { color: var(--fg); margin: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.info-list__mono { font-family: var(--font-mono); font-size: var(--text-xs); }

@media (max-width: 1024px) {
  .detail-grid { grid-template-columns: 1fr; }
}
</style>
