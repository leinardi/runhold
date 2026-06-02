<script setup lang="ts">
import { ref, computed } from 'vue'
import { useQueryClient } from '@tanstack/vue-query'
import { Boxes, RotateCcw, Trash2, Search, MoreHorizontal } from '@lucide/vue'
import type { Service } from '@/api/services'
import { restartService, deleteService } from '@/api/mutations'
import { errorMessage } from '@/api/client'
import { queryKeys } from '@/composables/useQueryKeys'
import { useToast } from '@/composables/useToast'
import StatusBadge from './StatusBadge.vue'
import TypeChip from './TypeChip.vue'
import ConfirmDangerDialog from './ConfirmDangerDialog.vue'
import InspectDrawer from './InspectDrawer.vue'
import { inspectService } from '@/api/services'

const props = defineProps<{
  service: Service
}>()

const queryClient = useQueryClient()
const toast = useToast()

const showRestartConfirm = ref(false)
const showRemoveConfirm = ref(false)
const showOverflow = ref(false)
const showInspect = ref(false)
const inspectData = ref<Record<string, unknown> | null>(null)
const inspectLoading = ref(false)
const actionPending = ref(false)

const isProtected = computed(() => props.service.labels?.['driftlock.protect'] === 'true')

const serviceStatus = computed(() => {
  const running = props.service.replicasRunning ?? 0
  const desired = props.service.replicasDesired ?? 0
  if (running === 0 && desired > 0) return 'failed' as const
  if (running < desired) return 'restarting' as const
  return 'running' as const
})

async function handleRestart() {
  showRestartConfirm.value = false
  actionPending.value = true
  try {
    await restartService(props.service.serviceId)
    toast.success(`Restarting ${props.service.name}`, {
      actionLabel: 'View in activity',
      actionTo: '/activity',
    })
    void queryClient.invalidateQueries({ queryKey: queryKeys.service(props.service.serviceId) })
    void queryClient.invalidateQueries({ queryKey: queryKeys.audit() })
  } catch (err) {
    console.error('restart service failed', err)
    toast.error(errorMessage(err, `Failed to restart ${props.service.name}`))
  } finally {
    actionPending.value = false
  }
}

async function handleRemove() {
  showRemoveConfirm.value = false
  actionPending.value = true
  try {
    await deleteService(props.service.serviceId)
    toast.success(`Removed ${props.service.name}`, {
      actionLabel: 'View in activity',
      actionTo: '/activity',
    })
    void queryClient.invalidateQueries({ queryKey: queryKeys.services() })
    void queryClient.invalidateQueries({ queryKey: queryKeys.audit() })
  } catch (err) {
    console.error('remove service failed', err)
    toast.error(errorMessage(err, `Failed to remove ${props.service.name}`))
  } finally {
    actionPending.value = false
  }
}

async function openInspect() {
  showOverflow.value = false
  showInspect.value = true
  inspectLoading.value = true
  try {
    inspectData.value = await inspectService(props.service.serviceId)
  } catch (err) {
    console.error('inspect service failed', err)
    inspectData.value = null
  } finally {
    inspectLoading.value = false
  }
}
</script>

<template>
  <article class="wcard">
    <header class="wcard__header">
      <div class="wcard__icon">
        <Boxes
          :size="20"
          :stroke-width="1.75"
          aria-hidden="true"
        />
      </div>
      <div class="wcard__meta">
        <RouterLink
          :to="`/workloads/${service.serviceId}`"
          class="wcard__name"
        >
          {{ service.name }}
        </RouterLink>
        <div class="wcard__chips">
          <TypeChip workload-type="swarm" />
          <span class="wcard__replicas">
            {{ service.replicasRunning ?? 0 }}/{{ service.replicasDesired ?? 0 }} replicas
          </span>
        </div>
      </div>
      <StatusBadge :status="serviceStatus" />
    </header>

    <div class="wcard__body">
      <span class="wcard__image">{{ service.imageRef }}</span>
    </div>

    <footer class="wcard__footer">
      <div class="wcard__actions">
        <button
          class="wcard__btn"
          title="Restart service"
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
          class="wcard__btn wcard__btn--icon"
          title="Inspect"
          @click="openInspect"
        >
          <Search
            :size="14"
            :stroke-width="1.75"
          />
        </button>

        <div class="wcard__overflow-wrap">
          <button
            class="wcard__btn wcard__btn--icon"
            title="More actions"
            @click="showOverflow = !showOverflow"
          >
            <MoreHorizontal
              :size="14"
              :stroke-width="1.75"
            />
          </button>

          <div
            v-if="showOverflow"
            class="overflow-menu"
            @mouseleave="showOverflow = false"
          >
            <button
              class="overflow-menu__item overflow-menu__item--danger"
              @click="showOverflow = false; showRemoveConfirm = true"
            >
              <Trash2
                :size="14"
                :stroke-width="1.75"
              />
              Remove
            </button>
          </div>
        </div>
      </div>
    </footer>
  </article>

  <ConfirmDangerDialog
    :open="showRestartConfirm"
    title="Restart service"
    :description="`Force-recreate all tasks for '${service.name}'? Running containers will restart briefly.`"
    confirm-label="Restart"
    :protected="false"
    @confirm="handleRestart"
    @cancel="showRestartConfirm = false"
  />

  <ConfirmDangerDialog
    :open="showRemoveConfirm"
    title="Remove service"
    :description="`Permanently remove '${service.name}'? This cannot be undone from DriftLock.`"
    confirm-label="Remove"
    :protected="isProtected"
    @confirm="handleRemove"
    @cancel="showRemoveConfirm = false"
  />

  <InspectDrawer
    :open="showInspect"
    :title="service.name"
    :data="inspectData"
    :loading="inspectLoading"
    @close="showInspect = false"
  />
</template>

<style scoped>
.wcard {
  background: var(--surface-1);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
  padding: var(--space-4);
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
  transition: border-color var(--dur-fast) var(--ease-out);
}

.wcard:hover {
  border-color: var(--border-default);
}

.wcard__header {
  display: flex;
  align-items: flex-start;
  gap: var(--space-3);
}

.wcard__icon {
  width: 36px;
  height: 36px;
  background: var(--primary-bg);
  border-radius: var(--radius-md);
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--primary);
  flex-shrink: 0;
}

.wcard__meta {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.wcard__name {
  font-size: var(--text-sm);
  font-weight: 600;
  color: var(--fg);
  text-decoration: none;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.wcard__name:hover {
  color: var(--primary);
}

.wcard__chips {
  display: flex;
  align-items: center;
  gap: var(--space-2);
}

.wcard__replicas {
  font-size: var(--text-xs);
  color: var(--fg-muted);
}

.wcard__body {
  border-top: 1px solid var(--border-subtle);
  padding-top: var(--space-3);
}

.wcard__image {
  font-family: var(--font-mono);
  font-size: var(--text-xs);
  color: var(--fg-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  display: block;
}

.wcard__footer {
  display: flex;
  align-items: center;
  justify-content: flex-end;
}

.wcard__actions {
  display: flex;
  align-items: center;
  gap: var(--space-1);
}

.wcard__btn {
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

.wcard__btn:hover:not(:disabled) {
  background: var(--surface-3);
  color: var(--fg);
}

.wcard__btn:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.wcard__btn--icon {
  padding: 5px;
}

.wcard__overflow-wrap {
  position: relative;
}

.overflow-menu {
  position: absolute;
  right: 0;
  bottom: calc(100% + 4px);
  background: var(--surface-1);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-md);
  box-shadow: var(--shadow-md);
  min-width: 140px;
  z-index: 20;
  padding: var(--space-1);
}

.overflow-menu__item {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  width: 100%;
  padding: 7px var(--space-3);
  border: none;
  background: transparent;
  border-radius: var(--radius-sm);
  font-size: var(--text-sm);
  cursor: pointer;
  color: var(--fg-muted);
}

.overflow-menu__item:hover {
  background: var(--surface-3);
  color: var(--fg);
}

.overflow-menu__item--danger:hover {
  background: var(--danger-bg);
  color: var(--danger);
}
</style>
