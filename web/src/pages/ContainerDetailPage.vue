<script setup lang="ts">
import { ref, computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useQuery, useQueryClient } from '@tanstack/vue-query'
import { ArrowLeft, RotateCcw, Square, Trash2, Search } from '@lucide/vue'
import { queryKeys } from '@/composables/useQueryKeys'
import { getContainer, inspectContainer } from '@/api/containers'
import { listAuditEvents } from '@/api/audit'
import { restartContainer, stopContainer, deleteContainer } from '@/api/mutations'
import { errorMessage } from '@/api/client'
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
const containerId = computed(() => route.params['containerId'] as string)

const showRestartConfirm = ref(false)
const showStopConfirm = ref(false)
const showRemoveConfirm = ref(false)
const showInspect = ref(false)
const inspectData = ref<Record<string, unknown> | null>(null)
const inspectLoading = ref(false)
const actionPending = ref(false)

const { data: container, isPending: containerPending } = useQuery({
  queryKey: computed(() => queryKeys.container(containerId.value)),
  queryFn: () => getContainer(containerId.value),
})

const { data: auditData, isPending: auditPending } = useQuery({
  queryKey: computed(() => queryKeys.audit({ targetId: containerId.value, limit: 10 })),
  queryFn: () => listAuditEvents({ targetId: containerId.value, limit: 10 }),
})

const isProtected = computed(() => container.value?.labels?.['driftlock.protect'] === 'true')

type ContainerStatus = 'running' | 'failed' | 'pending' | 'paused' | 'shutdown' | 'starting' | 'restarting' | 'complete'

const containerStatus = computed((): ContainerStatus => {
  const s = (container.value?.status ?? '').toLowerCase()
  if (s === 'running') return 'running'
  if (s === 'exited' || s === 'dead') return 'failed'
  if (s === 'paused') return 'paused'
  if (s === 'restarting') return 'restarting'
  return 'pending'
})

function formatDate(dateStr: string | null | undefined): string {
  if (!dateStr) return '—'
  return new Date(dateStr).toLocaleString()
}

async function handleRestart() {
  showRestartConfirm.value = false
  actionPending.value = true
  try {
    await restartContainer(containerId.value)
    toast.success(`Restarting ${container.value?.name}`, { actionLabel: 'View in activity', actionTo: '/activity' })
    void queryClient.invalidateQueries({ queryKey: queryKeys.container(containerId.value) })
    void queryClient.invalidateQueries({ queryKey: queryKeys.audit() })
  } catch (err) {
    console.error('restart container failed', err)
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
    toast.success(`Stopped ${container.value?.name}`)
    void queryClient.invalidateQueries({ queryKey: queryKeys.container(containerId.value) })
    void queryClient.invalidateQueries({ queryKey: queryKeys.audit() })
  } catch (err) {
    console.error('stop container failed', err)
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
    toast.success(`Removed ${container.value?.name}`)
    void queryClient.invalidateQueries({ queryKey: queryKeys.containers() })
    await router.push('/containers')
  } catch (err) {
    console.error('remove container failed', err)
    toast.error(errorMessage(err, 'Failed to remove container'))
  } finally {
    actionPending.value = false
  }
}

async function openInspect() {
  showInspect.value = true
  inspectLoading.value = true
  try {
    inspectData.value = await inspectContainer(containerId.value)
  } catch (err) {
    console.error('inspect container failed', err)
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
        to="/containers"
        class="detail__back"
      >
        <ArrowLeft
          :size="16"
          :stroke-width="1.75"
        />
        Containers
      </RouterLink>

      <template v-if="containerPending">
        <div class="detail__title-skeleton" />
      </template>
      <template v-else-if="container">
        <div class="detail__title-row">
          <h1 class="detail__title">
            {{ container.name }}
          </h1>
          <StatusBadge :status="containerStatus" />
        </div>
        <p class="detail__subtitle">
          {{ container.containerId.slice(0, 12) }}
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
          :disabled="actionPending"
          @click="showStopConfirm = true"
        >
          <Square
            :size="14"
            :stroke-width="1.75"
          />
          Stop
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
            Image
          </h2>
          <dl class="info-list">
            <dt>Image ref</dt>
            <dd class="info-list__mono">
              {{ container?.imageRef ?? '—' }}
            </dd>
            <dt>Image ID</dt>
            <dd class="info-list__mono">
              {{ container?.imageId ? container.imageId.slice(0, 16) : '—' }}
            </dd>
          </dl>
        </section>

        <section class="card">
          <h2 class="card__title">
            Runtime
          </h2>
          <dl class="info-list">
            <dt>Status</dt>
            <dd>{{ container?.status ?? '—' }}</dd>
            <dt>Health</dt>
            <dd>{{ container?.healthStatus ?? 'N/A' }}</dd>
            <dt>Restarts</dt>
            <dd>{{ container?.restartCount ?? 0 }}</dd>
            <dt>Node</dt>
            <dd>{{ container?.nodeId ?? '—' }}</dd>
            <dt>Compose project</dt>
            <dd>{{ container?.composeProject ?? 'N/A' }}</dd>
            <dt>Service</dt>
            <dd>{{ container?.serviceId ?? 'standalone' }}</dd>
            <dt>Created</dt>
            <dd>{{ formatDate(container?.createdAt) }}</dd>
            <dt>Started</dt>
            <dd>{{ formatDate(container?.startedAt) }}</dd>
          </dl>
        </section>
      </aside>
    </div>

    <ConfirmDangerDialog
      :open="showRestartConfirm"
      title="Restart container"
      :description="`Restart '${container?.name}'?`"
      confirm-label="Restart"
      :protected="false"
      @confirm="handleRestart"
      @cancel="showRestartConfirm = false"
    />

    <ConfirmDangerDialog
      :open="showStopConfirm"
      title="Stop container"
      :description="`Stop '${container?.name}'? It will not restart automatically.`"
      confirm-label="Stop"
      :protected="false"
      @confirm="handleStop"
      @cancel="showStopConfirm = false"
    />

    <ConfirmDangerDialog
      :open="showRemoveConfirm"
      title="Remove container"
      :description="`Permanently remove '${container?.name}'?`"
      confirm-label="Remove"
      :protected="isProtected"
      @confirm="handleRemove"
      @cancel="showRemoveConfirm = false"
    />

    <InspectDrawer
      :open="showInspect"
      :title="container?.name ?? containerId"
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
  transition: background var(--dur-fast) var(--ease-out), color var(--dur-fast) var(--ease-out);
}

.detail__btn:hover:not(:disabled) { background: var(--surface-2); color: var(--fg); }
.detail__btn:disabled { opacity: 0.5; cursor: not-allowed; }
.detail__btn--danger:hover:not(:disabled) { background: var(--danger-bg); border-color: var(--danger-border); color: var(--danger); }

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
.info-list__mono { font-family: var(--font-mono); font-size: var(--text-xs); }

@media (max-width: 1024px) {
  .detail-grid { grid-template-columns: 1fr; }
}
</style>
