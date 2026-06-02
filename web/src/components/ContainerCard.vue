<script setup lang="ts">
import { ref, computed } from 'vue'
import { useQueryClient } from '@tanstack/vue-query'
import { Box, RotateCcw, Search } from '@lucide/vue'
import type { Container } from '@/api/containers'
import { restartContainer } from '@/api/mutations'
import { errorMessage } from '@/api/client'
import { queryKeys } from '@/composables/useQueryKeys'
import { useToast } from '@/composables/useToast'
import StatusBadge from './StatusBadge.vue'
import ConfirmDangerDialog from './ConfirmDangerDialog.vue'
import InspectDrawer from './InspectDrawer.vue'
import { inspectContainer } from '@/api/containers'

const props = defineProps<{
  container: Container
}>()

const queryClient = useQueryClient()
const toast = useToast()

const showRestartConfirm = ref(false)
const showInspect = ref(false)
const inspectData = ref<Record<string, unknown> | null>(null)
const inspectLoading = ref(false)
const actionPending = ref(false)

type ContainerStatus = 'running' | 'failed' | 'pending' | 'paused' | 'shutdown' | 'starting' | 'restarting' | 'complete'

const containerStatus = computed((): ContainerStatus => {
  const s = props.container.status.toLowerCase()
  if (s === 'running') return 'running'
  if (s === 'exited' || s === 'dead') return 'failed'
  if (s === 'paused') return 'paused'
  if (s === 'restarting') return 'restarting'
  if (s === 'created') return 'pending'
  return 'pending'
})

function formatUptime(startedAt: string | null | undefined): string {
  if (!startedAt) return '—'
  const diff = Date.now() - new Date(startedAt).getTime()
  const mins = Math.floor(diff / 60_000)
  const hours = Math.floor(diff / 3_600_000)
  const days = Math.floor(diff / 86_400_000)
  if (days > 0) return `${days}d`
  if (hours > 0) return `${hours}h`
  return `${mins}m`
}

async function handleRestart() {
  showRestartConfirm.value = false
  actionPending.value = true
  try {
    await restartContainer(props.container.containerId)
    toast.success(`Restarting ${props.container.name}`, {
      actionLabel: 'View in activity',
      actionTo: '/activity',
    })
    void queryClient.invalidateQueries({ queryKey: queryKeys.container(props.container.containerId) })
    void queryClient.invalidateQueries({ queryKey: queryKeys.audit() })
  } catch (err) {
    console.error('restart container failed', err)
    toast.error(errorMessage(err, `Failed to restart ${props.container.name}`))
  } finally {
    actionPending.value = false
  }
}

async function openInspect() {
  showInspect.value = true
  inspectLoading.value = true
  try {
    inspectData.value = await inspectContainer(props.container.containerId)
  } catch (err) {
    console.error('inspect container failed', err)
    inspectData.value = null
  } finally {
    inspectLoading.value = false
  }
}
</script>

<template>
  <article class="ccard">
    <header class="ccard__header">
      <div class="ccard__icon">
        <Box
          :size="18"
          :stroke-width="1.75"
          aria-hidden="true"
        />
      </div>
      <div class="ccard__meta">
        <RouterLink
          :to="`/containers/${container.containerId}`"
          class="ccard__name"
        >
          {{ container.name }}
        </RouterLink>
        <div class="ccard__row">
          <span class="ccard__id">{{ container.containerId.slice(0, 12) }}</span>
          <span
            v-if="container.nodeId"
            class="ccard__node"
          >{{ container.nodeId.slice(0, 12) }}</span>
        </div>
      </div>
      <StatusBadge :status="containerStatus" />
    </header>

    <div class="ccard__body">
      <span class="ccard__image">{{ container.imageRef }}</span>
      <span class="ccard__uptime">Up {{ formatUptime(container.startedAt) }}</span>
    </div>

    <footer class="ccard__footer">
      <button
        class="ccard__btn"
        title="Restart container"
        :disabled="actionPending"
        @click="showRestartConfirm = true"
      >
        <RotateCcw
          :size="13"
          :stroke-width="1.75"
        />
        Restart
      </button>
      <button
        class="ccard__btn ccard__btn--icon"
        title="Inspect"
        @click="openInspect"
      >
        <Search
          :size="13"
          :stroke-width="1.75"
        />
      </button>
    </footer>
  </article>

  <ConfirmDangerDialog
    :open="showRestartConfirm"
    title="Restart container"
    :description="`Restart '${container.name}'?`"
    confirm-label="Restart"
    :protected="false"
    @confirm="handleRestart"
    @cancel="showRestartConfirm = false"
  />

  <InspectDrawer
    :open="showInspect"
    :title="container.name"
    :data="inspectData"
    :loading="inspectLoading"
    @close="showInspect = false"
  />
</template>

<style scoped>
.ccard {
  background: var(--surface-1);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
  padding: var(--space-4);
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
  transition: border-color var(--dur-fast) var(--ease-out);
}

.ccard:hover { border-color: var(--border-default); }

.ccard__header {
  display: flex;
  align-items: flex-start;
  gap: var(--space-3);
}

.ccard__icon {
  width: 32px;
  height: 32px;
  background: var(--surface-3);
  border-radius: var(--radius-md);
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--fg-muted);
  flex-shrink: 0;
}

.ccard__meta {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.ccard__name {
  font-size: var(--text-sm);
  font-weight: 600;
  color: var(--fg);
  text-decoration: none;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ccard__name:hover { color: var(--primary); }

.ccard__row {
  display: flex;
  gap: var(--space-2);
  align-items: center;
}

.ccard__id,
.ccard__node {
  font-family: var(--font-mono);
  font-size: var(--text-xs);
  color: var(--fg-faint);
}

.ccard__body {
  border-top: 1px solid var(--border-subtle);
  padding-top: var(--space-3);
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.ccard__image {
  font-family: var(--font-mono);
  font-size: var(--text-xs);
  color: var(--fg-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ccard__uptime {
  font-size: var(--text-xs);
  color: var(--fg-faint);
}

.ccard__footer {
  display: flex;
  align-items: center;
  gap: var(--space-1);
  justify-content: flex-end;
}

.ccard__btn {
  display: flex;
  align-items: center;
  gap: 5px;
  font-size: var(--text-xs);
  font-weight: 500;
  color: var(--fg-muted);
  background: transparent;
  border: 1px solid transparent;
  border-radius: var(--radius-md);
  padding: 5px 8px;
  cursor: pointer;
  transition:
    background var(--dur-fast) var(--ease-out),
    color var(--dur-fast) var(--ease-out);
}

.ccard__btn:hover:not(:disabled) {
  background: var(--surface-3);
  color: var(--fg);
}

.ccard__btn:disabled { opacity: 0.5; cursor: not-allowed; }
.ccard__btn--icon { padding: 5px; }
</style>
