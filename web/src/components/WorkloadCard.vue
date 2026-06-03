<script setup lang="ts">
import { ref, computed } from 'vue'
import { useRouter } from 'vue-router'
import { useQueryClient } from '@tanstack/vue-query'
import { Box, Boxes, FileJson, RotateCcw, ScrollText, SquareTerminal, Trash2 } from '@lucide/vue'
import type { Service } from '@/api/services'
import { inspectService } from '@/api/services'
import { restartService, deleteService } from '@/api/mutations'
import { errorMessage } from '@/api/client'
import { queryKeys } from '@/composables/useQueryKeys'
import { useToast } from '@/composables/useToast'
import { TooltipProvider, Tooltip, TooltipTrigger, TooltipContent } from '@/components/ui/tooltip'
import { Button } from '@/components/ui/button'
import StatusBadge from './StatusBadge.vue'
import TypeChip from './TypeChip.vue'
import UpdateBadge from './UpdateBadge.vue'
import StaleMarker from './StaleMarker.vue'
import ConfirmDangerDialog from './ConfirmDangerDialog.vue'
import InspectDrawer from './InspectDrawer.vue'
import DropdownMenu from '@/components/ui/dropdown-menu/DropdownMenu.vue'
import DropdownMenuTrigger from '@/components/ui/dropdown-menu/DropdownMenuTrigger.vue'
import DropdownMenuContent from '@/components/ui/dropdown-menu/DropdownMenuContent.vue'
import DropdownMenuItem from '@/components/ui/dropdown-menu/DropdownMenuItem.vue'

const props = defineProps<{
  service: Service
  stale?: boolean
}>()

const router = useRouter()
const queryClient = useQueryClient()
const toast = useToast()

const showConfirm = ref(false)
const showInspect = ref(false)
const inspectData = ref<Record<string, unknown> | null>(null)
const inspectLoading = ref(false)

const isProtected = computed(() => props.service.labels?.['driftlock.protect'] === 'true')

const replicaText = computed(() => {
  const r = props.service.replicasRunning ?? 0
  const d = props.service.replicasDesired ?? 0
  return `${r}/${d}`
})

const serviceStatus = computed(() => {
  const r = props.service.replicasRunning ?? 0
  const d = props.service.replicasDesired ?? 0
  if (d === 0) return 'paused'
  if (r === d) return 'running'
  if (r === 0) return 'failed'
  return 'pending'
})

function navigateToDetail() {
  void router.push(`/workloads/${props.service.serviceId}`)
}

function handleKeyDown(e: KeyboardEvent) {
  if (e.key === 'Enter' || e.key === ' ') {
    e.preventDefault()
    navigateToDetail()
  }
}

async function handleRestart(e: Event) {
  e.stopPropagation()
  try {
    await restartService(props.service.serviceId)
    toast.success(`Restarting ${props.service.name}`, {
      actionLabel: 'View in activity',
      actionTo: '/activity',
    })
    void queryClient.invalidateQueries({ queryKey: queryKeys.service(props.service.serviceId) })
  } catch (err) {
    toast.error(errorMessage(err, `Failed to restart ${props.service.name}`))
  }
}

async function handleRemove() {
  try {
    await deleteService(props.service.serviceId)
    toast.success(`Removed ${props.service.name}`, { actionLabel: 'View in activity', actionTo: '/activity' })
    void queryClient.invalidateQueries({ queryKey: queryKeys.services() })
  } catch (err) {
    toast.error(errorMessage(err, `Failed to remove ${props.service.name}`))
  }
}

async function handleInspect(e: Event) {
  e.stopPropagation()
  showInspect.value = true
  inspectLoading.value = true
  try {
    inspectData.value = await inspectService(props.service.serviceId)
  } catch {
    inspectData.value = null
  } finally {
    inspectLoading.value = false
  }
}

const staleTooltip = 'Agent offline — action unavailable'
const terminalTooltip = 'Available in v0.3'
</script>

<template>
  <TooltipProvider :delay-duration="300">
    <article
      class="wcard"
      role="button"
      tabindex="0"
      :aria-label="`Open ${service.name}`"
      @click="navigateToDetail"
      @keydown="handleKeyDown"
    >
      <!-- Header -->
      <div class="wcard-h">
        <span class="si">
          <component
            :is="service.mode === 'replicated' || service.mode === 'global' ? Boxes : Box"
            :size="17"
            :stroke-width="1.75"
          />
        </span>
        <div class="wcard-id">
          <div class="nm">
            {{ service.name }}
          </div>
          <div class="sub faint mono">
            {{ replicaText }}
          </div>
        </div>
        <TypeChip workload-type="swarm" />
      </div>

      <!-- Status row -->
      <div class="wcard-status">
        <StatusBadge :status="serviceStatus" />
        <StaleMarker
          v-if="stale"
          stale
          :last-seen-at="undefined"
        />
      </div>

      <!-- Fields -->
      <div class="wcard-fields">
        <span class="fk">Image</span>
        <span class="fv mono img">{{ service.imageRef }}</span>
        <span class="fk">Update</span>
        <span class="fv">
          <UpdateBadge :update-status="service.updateState ?? undefined" />
        </span>
      </div>

      <!-- Footer actions -->
      <div
        class="wcard-foot"
        @click.stop
      >
        <div
          class="qa"
          role="toolbar"
          :aria-label="`Actions for ${service.name}`"
        >
          <!-- Logs -->
          <Tooltip>
            <TooltipTrigger as-child>
              <Button
                variant="ghost"
                size="icon"
                class="cardact"
                :disabled="stale"
                aria-label="Logs"
              >
                <ScrollText :size="16" />
              </Button>
            </TooltipTrigger>
            <TooltipContent>{{ stale ? staleTooltip : 'Logs' }}</TooltipContent>
          </Tooltip>

          <!-- Terminal (always disabled) -->
          <Tooltip>
            <TooltipTrigger as-child>
              <Button
                variant="ghost"
                size="icon"
                class="cardact"
                disabled
                aria-label="Terminal"
              >
                <SquareTerminal :size="16" />
              </Button>
            </TooltipTrigger>
            <TooltipContent>{{ terminalTooltip }}</TooltipContent>
          </Tooltip>

          <!-- Restart -->
          <Tooltip>
            <TooltipTrigger as-child>
              <Button
                variant="ghost"
                size="icon"
                class="cardact"
                :disabled="stale"
                aria-label="Restart"
                @click="handleRestart"
              >
                <RotateCcw :size="16" />
              </Button>
            </TooltipTrigger>
            <TooltipContent>{{ stale ? staleTooltip : 'Restart' }}</TooltipContent>
          </Tooltip>

          <!-- Inspect -->
          <Tooltip>
            <TooltipTrigger as-child>
              <Button
                variant="ghost"
                size="icon"
                class="cardact"
                aria-label="Inspect"
                @click="handleInspect"
              >
                <FileJson :size="16" />
              </Button>
            </TooltipTrigger>
            <TooltipContent>Inspect</TooltipContent>
          </Tooltip>

          <!-- Overflow -->
          <DropdownMenu>
            <DropdownMenuTrigger as-child>
              <Button
                variant="ghost"
                size="icon"
                class="cardact"
                aria-label="More actions"
                @click.stop
              >
                <span class="more-glyph">···</span>
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent @click.stop>
              <DropdownMenuItem
                :disabled="stale || isProtected"
                class="item-danger"
                @click="showConfirm = true"
              >
                <Trash2 :size="15" />Remove
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
      </div>
    </article>

    <ConfirmDangerDialog
      :open="showConfirm"
      title="Remove service"
      :description="`Remove ${service.name} from the cluster? This stops all tasks and deletes the service.`"
      confirm-label="Remove"
      :protected="isProtected"
      @confirm="handleRemove"
      @cancel="showConfirm = false"
    />

    <InspectDrawer
      :open="showInspect"
      :title="service.name"
      :data="inspectData"
      :loading="inspectLoading"
      @close="showInspect = false"
    />
  </TooltipProvider>
</template>

<style scoped>
.wcard {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
  text-align: left;
  background: var(--surface-2);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
  padding: var(--space-3-5) var(--space-4) var(--space-3);
  min-width: 0;
  cursor: pointer;
  transition:
    border-color var(--dur-fast) var(--ease-out),
    background var(--dur-fast) var(--ease-out),
    box-shadow var(--dur-fast) var(--ease-out);
}

.wcard:hover {
  border-color: var(--border-default);
  background: var(--surface-1);
  box-shadow: var(--shadow-sm);
}

.wcard:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: 2px;
}

.wcard-h {
  display: flex;
  align-items: center;
  gap: var(--space-3);
}

.si {
  width: 32px;
  height: 32px;
  flex: none;
  border-radius: var(--radius-md);
  background: var(--surface-3);
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--fg-subtle);
}

.wcard-id {
  flex: 1;
  min-width: 0;
}

.nm {
  font-weight: var(--weight-semibold);
  font-size: var(--text-base);
  color: var(--fg);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.sub {
  font-size: var(--text-caption);
  margin-top: var(--space-0-5);
  color: var(--fg-subtle);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mono {
  font-family: var(--font-mono);
}

.faint {
  color: var(--fg-faint);
}

.wcard-status {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-2);
}

.wcard-fields {
  display: grid;
  grid-template-columns: auto 1fr;
  gap: var(--space-2) var(--space-3-5);
  align-items: center;
}

.fk {
  font-family: var(--font-cond);
  font-size: var(--text-nano);
  font-weight: var(--weight-semibold);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  color: var(--fg-faint);
}

.fv {
  font-size: var(--text-caption);
  color: var(--fg);
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.fv.mono {
  font-family: var(--font-mono);
  color: var(--fg-muted);
  font-size: var(--text-caption);
}

.img {
  font-size: var(--text-caption);
}

.wcard-foot {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  margin-top: auto;
  padding-top: var(--space-2-5);
  border-top: 1px solid var(--border-subtle);
}

.qa {
  display: flex;
  align-items: center;
  gap: var(--space-1);
  flex-wrap: wrap;
}

.cardact {
  width: 36px !important;
  height: 36px !important;
  flex: none;
  border-radius: var(--radius-md) !important;
  border: 1px solid var(--border-subtle) !important;
  background: transparent !important;
  color: var(--fg-muted) !important;
  padding: 0 !important;
}

.cardact:hover:not(:disabled) {
  background: var(--surface-3) !important;
  color: var(--fg) !important;
  border-color: var(--border-default) !important;
}

.cardact:disabled {
  opacity: 0.4;
}

.item-danger {
  color: var(--danger-fg);
}

.item-danger:hover {
  color: var(--danger-fg);
  background: var(--danger-bg);
}

.more-glyph {
  font-size: var(--text-xl);
  line-height: 1;
  letter-spacing: var(--space-0-5);
}
</style>
