<script setup lang="ts">
import { computed } from 'vue'
import { useRouter } from 'vue-router'
import { Server, Boxes, Box, FileJson, Trash2 } from '@lucide/vue'
import { TooltipProvider, Tooltip, TooltipTrigger, TooltipContent } from '@/components/ui/tooltip'
import { Button } from '@/components/ui/button'
import type { Node } from '@/api/nodes'
import AgentPill from './AgentPill.vue'

const props = defineProps<{
  node: Node
}>()

const router = useRouter()

const isOffline = computed(() => props.node.agentStatus === 'offline')
const isLeader = computed(() => props.node.managerStatus === 'leader')

function navigateToDetail() {
  void router.push(`/nodes/${props.node.nodeId}`)
}

function handleKeyDown(e: KeyboardEvent) {
  if (e.key === 'Enter' || e.key === ' ') {
    e.preventDefault()
    navigateToDetail()
  }
}

type AgentStatus = 'online' | 'degraded' | 'offline'

function toAgentStatus(s: string | null | undefined): AgentStatus {
  if (s === 'online' || s === 'degraded' || s === 'offline') return s
  return 'offline'
}
</script>

<template>
  <TooltipProvider :delay-duration="300">
    <article
      class="ncard"
      role="button"
      tabindex="0"
      :aria-label="`Open node ${node.hostname}`"
      @click="navigateToDetail"
      @keydown="handleKeyDown"
    >
      <!-- Header -->
      <div class="ncard-h">
        <span class="si">
          <Server
            :size="17"
            :stroke-width="1.75"
          />
        </span>
        <div class="ncard-id">
          <div class="nm">
            {{ node.hostname }}
            <span
              v-if="isLeader"
              class="leadtag"
            >leader</span>
          </div>
          <div class="faint mono sub">
            {{ node.addr ?? node.nodeId.slice(0, 12) }} · {{ node.role }}
          </div>
        </div>
        <AgentPill
          :status="toAgentStatus(node.agentStatus)"
          :pulse="node.agentStatus === 'online'"
        />
      </div>

      <!-- Disk gauge (no disk data in API yet — show empty bar) -->
      <div class="ncard-disk">
        <div class="bar-row">
          <div class="lab">
            <span>Disk</span>
            <span class="mono">{{ isOffline ? 'unknown' : '—' }}</span>
          </div>
          <div
            class="gauge"
            aria-hidden="true"
          >
            <i />
          </div>
          <div class="lab">
            <span class="faint">{{ isOffline ? 'agent offline · stale' : 'reclaimable' }}</span>
            <span
              class="mono"
              :style="{ color: isOffline ? 'var(--fg-faint)' : 'var(--fg)' }"
            >—</span>
          </div>
        </div>
      </div>

      <!-- Stats row -->
      <div class="ncard-stats">
        <span class="nstat">
          <Boxes
            :size="14"
            class="faint"
          />
          <b class="mono">—</b> services
        </span>
        <span class="nstat">
          <Box
            :size="14"
            class="faint"
          />
          <b class="mono">—</b> containers
        </span>
        <span class="nstat">
          <span class="faint">CPU</span>
          <b class="mono">{{ node.cpuCount ?? '—' }}</b>
        </span>
      </div>

      <!-- Footer -->
      <div
        class="ncard-foot"
        @click.stop
      >
        <!-- Inspect -->
        <Tooltip>
          <TooltipTrigger as-child>
            <Button
              variant="ghost"
              size="icon"
              class="cardact"
              aria-label="Inspect"
              @click="navigateToDetail"
            >
              <FileJson :size="16" />
            </Button>
          </TooltipTrigger>
          <TooltipContent>Inspect</TooltipContent>
        </Tooltip>

        <!-- Prune -->
        <Tooltip>
          <TooltipTrigger as-child>
            <Button
              variant="ghost"
              size="icon"
              class="cardact"
              :disabled="isOffline"
              aria-label="Prune"
              @click="navigateToDetail"
            >
              <Trash2 :size="16" />
            </Button>
          </TooltipTrigger>
          <TooltipContent>{{ isOffline ? 'Agent offline — prune disabled' : 'Prune' }}</TooltipContent>
        </Tooltip>

        <Button
          variant="ghost"
          size="sm"
          class="open-btn"
          @click="navigateToDetail"
        >
          Open
        </Button>
      </div>
    </article>
  </TooltipProvider>
</template>

<style scoped>
.ncard {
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

.ncard:hover {
  border-color: var(--border-default);
  background: var(--surface-1);
  box-shadow: var(--shadow-sm);
}

.ncard:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: 2px;
}

.ncard-h {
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

.ncard-id {
  flex: 1;
  min-width: 0;
}

.nm {
  font-weight: var(--weight-semibold);
  font-size: var(--text-base);
  display: flex;
  align-items: center;
  gap: var(--space-2);
  color: var(--fg);
}

.sub {
  font-size: var(--text-caption);
  margin-top: var(--space-0-5);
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

.leadtag {
  font-family: var(--font-cond);
  font-size: var(--text-nano);
  font-weight: var(--weight-semibold);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  color: var(--fg-subtle);
  background: var(--surface-3);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-xs);
  padding: 1px var(--space-1-5);
}

.ncard-disk {
  padding: 0;
}

.bar-row {
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
}

.lab {
  display: flex;
  justify-content: space-between;
  font-size: var(--text-caption);
  color: var(--fg-subtle);
}

.gauge {
  display: flex;
  height: 6px;
  border-radius: var(--radius-full);
  background: var(--surface-3);
  overflow: hidden;
}

.gauge i {
  display: block;
  height: 100%;
  border-radius: var(--radius-full);
}

.ncard-stats {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-2) var(--space-4);
  font-size: var(--text-caption);
  color: var(--fg-subtle);
}

.nstat {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
}

.nstat b {
  color: var(--fg);
  font-weight: var(--weight-semibold);
}

.ncard-foot {
  display: flex;
  align-items: center;
  gap: var(--space-1);
  margin-top: auto;
  padding-top: var(--space-2-5);
  border-top: 1px solid var(--border-subtle);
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

.open-btn {
  margin-left: auto;
  height: 28px !important;
  font-size: var(--text-caption) !important;
  color: var(--fg-muted) !important;
}
</style>
