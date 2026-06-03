<script setup lang="ts">
import { ref, computed } from 'vue'
import { useRouter } from 'vue-router'
import { useQueryClient } from '@tanstack/vue-query'
import {
  Box,
  Boxes,
  Copy,
  FileJson,
  MoreHorizontal,
  RefreshCw,
  RotateCcw,
  ScrollText,
  SquareTerminal,
  Square,
  Trash2,
} from '@lucide/vue'
import {
  DropdownMenuRoot as RootDropdownMenu,
  DropdownMenuTrigger as RootDropdownMenuTrigger,
  DropdownMenuPortal,
  DropdownMenuContent as RootDropdownMenuContent,
  DropdownMenuItem as RootDropdownMenuItem,
  DropdownMenuSeparator as RootDropdownMenuSeparator,
} from 'reka-ui'
import type { Service } from '@/api/services'
import { inspectService } from '@/api/services'
import { restartService, deleteService } from '@/api/mutations'
import { errorMessage } from '@/api/client'
import { queryKeys } from '@/composables/useQueryKeys'
import { useToast } from '@/composables/useToast'
import { serviceStatus } from '@/lib/serviceStatus'
import { TooltipProvider, Tooltip, TooltipTrigger, TooltipContent } from '@/components/ui/tooltip'
import { Button } from '@/components/ui/button'
import StatusBadge from './StatusBadge.vue'
import TypeChip from './TypeChip.vue'
import UpdateBadge from './UpdateBadge.vue'
import StaleMarker from './StaleMarker.vue'
import DriftBadge from './DriftBadge.vue'
import NodeChip from './NodeChip.vue'
import ConfirmDangerDialog from './ConfirmDangerDialog.vue'
import InspectDrawer from './InspectDrawer.vue'

const props = defineProps<{
  service: Service
  stale?: boolean
  nodeIds?: string[]
}>()

const router = useRouter()
const queryClient = useQueryClient()
const toast = useToast()

const showConfirm = ref(false)
const showInspect = ref(false)
const inspectData = ref<Record<string, unknown> | null>(null)
const inspectLoading = ref(false)

const isProtected = computed(() => props.service.labels?.['driftlock.protect'] === 'true')
const isStandalone = computed(() =>
  props.service.mode !== 'replicated' &&
  props.service.mode !== 'global' &&
  props.service.mode !== 'replicated-job' &&
  props.service.mode !== 'global-job' &&
  !props.service.stackName,
)

const workloadType = computed(() => {
  if (
    props.service.mode === 'replicated' ||
    props.service.mode === 'global' ||
    props.service.mode === 'replicated-job' ||
    props.service.mode === 'global-job'
  ) return 'swarm' as const
  if (props.service.stackName) return 'compose' as const
  return 'standalone' as const
})

const subLine = computed(() => {
  const r = props.service.replicasRunning ?? 0
  const d = props.service.replicasDesired ?? 0
  return `${r}/${d} · —`
})

const computedStatus = computed(() => serviceStatus(props.service))

const driftFlags = computed(() => {
  const flags: string[] = []
  if (props.stale) flags.push('agent-offline')
  return flags
})

const showForceRefresh = computed(() => {
  const u = props.service.updateState
  return !!u && !['current', 'available', 'update-available'].includes(u)
})

const showRefreshDigest = computed(() =>
  props.service.updateState === 'available' || props.service.updateState === 'update-available',
)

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

async function handleCopyId(e: Event) {
  e.stopPropagation()
  try {
    await navigator.clipboard.writeText(props.service.serviceId)
    toast.success('Copied workload ID')
  } catch {
    toast.error('Failed to copy workload ID')
  }
}

function handleRefreshDigest(e: Event) {
  e.stopPropagation()
  toast.success('Digest refresh available in v0.2')
}

const staleTooltip = 'Agent offline — action unavailable'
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
            :is="isStandalone ? Box : Boxes"
            :size="17"
            :stroke-width="1.75"
          />
        </span>
        <div class="wcard-id">
          <div class="nm">
            {{ service.name }}
          </div>
          <div class="sub faint mono">
            {{ subLine }}
          </div>
        </div>
        <TypeChip :workload-type="workloadType" />
      </div>

      <!-- Status row -->
      <div class="wcard-status">
        <StatusBadge :status="computedStatus" />
        <StaleMarker
          v-if="stale"
          stale
          :last-seen-at="service.collectedAt"
        />
        <DriftBadge
          v-for="flag in driftFlags"
          :key="flag"
          :type="flag"
        />
      </div>

      <!-- Fields -->
      <div class="wcard-fields">
        <span class="fk">Image</span>
        <span class="fv mono img">{{ service.imageRef }}</span>
        <span class="fk">Update</span>
        <span class="fv">
          <UpdateBadge
            :update-status="service.updateState ?? 'current'"
            :stale="stale"
          />
        </span>
        <span class="fk">Node(s)</span>
        <span class="fv">
          <span
            v-if="nodeIds && nodeIds.length"
            class="nodechips"
          >
            <NodeChip
              v-for="n in nodeIds"
              :key="n"
              :node-id="n"
            />
          </span>
          <span
            v-else
            class="faint"
          >—</span>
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
          <span
            v-if="stale"
            class="has-tip"
          >
            <Button
              variant="ghost"
              size="icon"
              class="cardact"
              disabled
              aria-label="Logs"
            >
              <ScrollText :size="16" />
            </Button>
            <span class="tip">{{ staleTooltip }}</span>
          </span>
          <Tooltip v-else>
            <TooltipTrigger as-child>
              <Button
                variant="ghost"
                size="icon"
                class="cardact"
                aria-label="Logs"
              >
                <ScrollText :size="16" />
              </Button>
            </TooltipTrigger>
            <TooltipContent>Logs</TooltipContent>
          </Tooltip>

          <!-- Restart -->
          <span
            v-if="stale"
            class="has-tip"
          >
            <Button
              variant="ghost"
              size="icon"
              class="cardact"
              disabled
              aria-label="Restart"
            >
              <RotateCcw :size="16" />
            </Button>
            <span class="tip">{{ staleTooltip }}</span>
          </span>
          <Tooltip v-else>
            <TooltipTrigger as-child>
              <Button
                variant="ghost"
                size="icon"
                class="cardact"
                aria-label="Restart"
                @click="handleRestart"
              >
                <RotateCcw :size="16" />
              </Button>
            </TooltipTrigger>
            <TooltipContent>Restart</TooltipContent>
          </Tooltip>

          <!-- Overflow ⋯ -->
          <RootDropdownMenu>
            <RootDropdownMenuTrigger
              as-child
              @click.stop
            >
              <Button
                variant="ghost"
                size="icon"
                class="cardact"
                aria-label="More actions"
              >
                <MoreHorizontal :size="16" />
              </Button>
            </RootDropdownMenuTrigger>
            <DropdownMenuPortal>
              <RootDropdownMenuContent
                class="ovf-menu"
                align="end"
                :side-offset="6"
                @click.stop
              >
                <!-- Inspect — always enabled -->
                <RootDropdownMenuItem
                  as-child
                  @select.prevent
                >
                  <button
                    class="ovf-item"
                    @click="handleInspect"
                  >
                    <FileJson :size="15" />
                    Inspect
                  </button>
                </RootDropdownMenuItem>

                <!-- Terminal — always disabled at v0.1 -->
                <RootDropdownMenuItem
                  as-child
                  disabled
                >
                  <button
                    class="ovf-item"
                    disabled
                  >
                    <SquareTerminal :size="15" />
                    Terminal
                    <span class="ovf-hint">v0.3</span>
                  </button>
                </RootDropdownMenuItem>

                <!-- Copy workload ID — always enabled -->
                <RootDropdownMenuItem
                  as-child
                  @select.prevent
                >
                  <button
                    class="ovf-item"
                    @click="handleCopyId"
                  >
                    <Copy :size="15" />
                    Copy workload ID
                  </button>
                </RootDropdownMenuItem>

                <!-- Force refresh against policy — only for Pinned/Monitor/Major/Auth-failed (v0.2+) -->
                <RootDropdownMenuItem
                  v-if="showForceRefresh"
                  as-child
                  :disabled="stale"
                  @select.prevent
                >
                  <button
                    class="ovf-item"
                    :disabled="stale || undefined"
                  >
                    <RefreshCw :size="15" />
                    Force refresh against policy
                    <span
                      v-if="stale"
                      class="ovf-hint"
                    >Agent offline</span>
                  </button>
                </RootDropdownMenuItem>

                <!-- Stop — standalone workloads only (v0.6+) -->
                <RootDropdownMenuItem
                  v-if="isStandalone"
                  as-child
                  :disabled="stale"
                  @select.prevent
                >
                  <button
                    class="ovf-item"
                    :disabled="stale || undefined"
                  >
                    <Square :size="15" />
                    Stop
                    <span
                      v-if="stale"
                      class="ovf-hint"
                    >Agent offline</span>
                  </button>
                </RootDropdownMenuItem>

                <RootDropdownMenuSeparator class="ovf-sep" />

                <!-- Remove — danger -->
                <RootDropdownMenuItem
                  as-child
                  :disabled="stale || isProtected"
                  @select.prevent
                >
                  <button
                    class="ovf-item danger"
                    :disabled="stale || isProtected || undefined"
                    @click="showConfirm = true"
                  >
                    <Trash2 :size="15" />
                    Remove
                    <span
                      v-if="stale"
                      class="ovf-hint"
                    >Agent offline</span>
                  </button>
                </RootDropdownMenuItem>
              </RootDropdownMenuContent>
            </DropdownMenuPortal>
          </RootDropdownMenu>
        </div>

        <!-- Refresh digest — conditional primary, right-aligned -->
        <span
          v-if="showRefreshDigest && stale"
          class="has-tip refresh-primary"
        >
          <Button
            class="btn-primary-sm"
            disabled
          >
            <RefreshCw :size="14" />
            Refresh digest
          </Button>
          <span class="tip">{{ staleTooltip }}</span>
        </span>
        <Button
          v-else-if="showRefreshDigest"
          class="btn-primary-sm refresh-primary"
          @click="handleRefreshDigest"
        >
          <RefreshCw :size="14" />
          Refresh digest
        </Button>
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
  font-size: var(--text-md);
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

.nodechips {
  display: flex;
  gap: var(--space-1-5);
  flex-wrap: wrap;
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

.refresh-primary {
  margin-left: auto;
}

.btn-primary-sm {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  height: 30px;
  padding: 0 var(--space-3);
  font-size: var(--text-sm);
  font-weight: var(--weight-medium);
  border-radius: var(--radius-md);
  background: var(--primary);
  color: var(--primary-fg, #fff);
  border: none;
  cursor: pointer;
  transition: opacity var(--dur-fast);
}

.btn-primary-sm:hover:not(:disabled) {
  opacity: 0.9;
}

.btn-primary-sm:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}
</style>
