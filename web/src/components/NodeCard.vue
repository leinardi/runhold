<!--
  - This file is part of Runhold.
  -
  - Copyright (c) 2026 Roberto Leinardi
  -
  - Runhold is free software: you can redistribute it and/or modify
  - it under the terms of the GNU General Public License as published by
  - the Free Software Foundation, either version 3 of the License, or
  - (at your option) any later version.
  -
  - Runhold is distributed in the hope that it will be useful,
  - but WITHOUT ANY WARRANTY; without even the implied warranty of
  - MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
  - GNU General Public License for more details.
  -
  - You should have received a copy of the GNU General Public License
  - along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
  -->

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { Server, Boxes, Box, Cpu, MemoryStick, FileJson, Trash2 } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import type { Node } from '@/api/nodes'
import { formatBytes } from '@/lib/pruneFormat'
import AgentPill from './AgentPill.vue'
import RuntimeDrawer from './RuntimeDrawer.vue'

const { t } = useI18n()

// This component renders the card and the dialogs it opens as siblings, so Vue has no single root
// to hand a parent's attributes to and silently drops them. The list pages address a card by
// attribute — the row id the keyboard focuses by, and the roving tabindex — so those have to be
// placed deliberately, on the card itself.
defineOptions({ inheritAttrs: false })

const props = defineProps<{
  node: Node
  // The disk-pressure verdict for this node, as the problems projection reported it — the page
  // passes it in rather than the card comparing a percentage itself. The thresholds are controller
  // config, and a card that computed its own answer would disagree with the dashboard row for the
  // same node the first time an operator retuned them.
  diskPressure?: 'danger' | 'warn'
}>()

const router = useRouter()

const isOffline = computed(() => props.node.agentStatus === 'offline')
const isLeader = computed(() => props.node.managerStatus === 'leader')
const showInspect = ref(false)

const pressure = computed(() => (isOffline.value ? undefined : props.diskPressure))

// An offline agent's last reading is stale by definition, and the card says so rather than showing
// a number that stopped being true when the heartbeat did.
const disk = computed(() => (isOffline.value ? undefined : props.node.telemetry))
const usedPercent = computed(() => disk.value?.diskUsedPercent ?? null)
const reclaimableBytes = computed(() => disk.value?.reclaimableBytes ?? null)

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
  <article
    class="ncard"
    role="button"
    tabindex="0"
    :aria-label="t('nodes.card.openAriaLabel', { name: node.hostname })"
    v-bind="$attrs"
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
          >{{ t('nodes.card.leader') }}</span>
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

    <!-- Disk gauge — the reading this node's own agent took; empty until one arrives -->
    <div class="ncard-disk">
      <div class="bar-row">
        <div class="lab">
          <span>
            {{ t('nodes.card.disk') }}
            <span
              v-if="pressure"
              class="pressure-tag"
              :class="pressure"
              :title="pressure === 'danger'
                ? t('nodes.card.diskPressure.dangerTitle')
                : t('nodes.card.diskPressure.warnTitle')"
            >{{ pressure === 'danger'
              ? t('nodes.card.diskPressure.danger')
              : t('nodes.card.diskPressure.warn') }}</span>
          </span>
          <span class="mono">{{
            isOffline
              ? t('nodes.card.diskUnknown')
              : usedPercent === null ? '—' : t('nodes.card.diskUsedPercent', { percent: Math.round(usedPercent) })
          }}</span>
        </div>
        <div
          class="gauge"
          aria-hidden="true"
        >
          <i
            v-if="usedPercent !== null"
            :class="pressure ? `gauge--${pressure}` : undefined"
            :style="{ width: `${Math.min(100, Math.max(0, usedPercent))}%` }"
          />
        </div>
        <div class="lab">
          <span class="faint">{{ isOffline ? t('nodes.card.diskOfflineStale') : t('nodes.card.diskReclaimable') }}</span>
          <span
            class="mono"
            :class="{ faint: isOffline }"
          >{{ reclaimableBytes === null ? '—' : formatBytes(reclaimableBytes) }}</span>
        </div>
      </div>
    </div>

    <!-- Stats row -->
    <!-- Counts from the controller's inventory, '—' when it could not count them (null is not zero).
         Capacity, not usage: vCPU and RAM come off the node payload like the rest, stay true while
         the agent is offline, and need no per-card sampling. -->
    <div class="ncard-stats">
      <span class="nstat">
        <Boxes
          :size="14"
          class="faint"
          aria-hidden="true"
        />
        <b class="mono">{{ node.serviceCount ?? '—' }}</b> {{ t('nodes.card.services') }}
      </span>
      <span class="nstat">
        <Box
          :size="14"
          class="faint"
          aria-hidden="true"
        />
        <b class="mono">{{ node.containerCount ?? '—' }}</b> {{ t('nodes.card.containers') }}
      </span>
      <span class="nstat">
        <Cpu
          :size="14"
          class="faint"
          aria-hidden="true"
        />
        <b class="mono">{{ node.cpuCount ?? '—' }}</b> {{ t('nodes.card.vcpu') }}
      </span>
      <span class="nstat">
        <MemoryStick
          :size="14"
          class="faint"
          aria-hidden="true"
        />
        <b class="mono">{{ node.memBytes == null ? '—' : formatBytes(node.memBytes) }}</b> {{ t('nodes.card.ram') }}
      </span>
    </div>

    <!-- Footer -->
    <div
      class="ncard-foot"
      @click.stop
    >
      <div
        class="qa"
        role="toolbar"
        :aria-label="t('nodes.card.actionsAriaLabel', { name: node.hostname })"
      >
        <!-- Inspect -->
        <Button
          variant="card-action"
          :aria-label="t('nodes.card.action.inspect')"
          :title="t('nodes.card.action.inspectTitle')"
          @click.stop="showInspect = true"
        >
          <FileJson :size="16" />
        </Button>

        <!-- Prune -->
        <span
          v-if="isOffline"
          :title="t('nodes.card.action.pruneDisabledTitle')"
        >
          <Button
            variant="card-action"
            disabled
            :aria-label="t('nodes.card.action.prune')"
          >
            <Trash2 :size="16" />
          </Button>
        </span>
        <Button
          v-else
          variant="card-action"
          :aria-label="t('nodes.card.action.prune')"
          :title="t('nodes.card.action.pruneTitle')"
          @click.stop="navigateToDetail"
        >
          <Trash2 :size="16" />
        </Button>
      </div>
    </div>
  </article>

  <RuntimeDrawer
    :open="showInspect"
    target-type="node"
    :target-id="node.nodeId"
    :title="node.hostname"
    :subtitle="node.addr ?? node.nodeId.slice(0, 12)"
    :agent-id="node.agentId ?? null"
    :agent-status="node.agentStatus ?? null"
    @close="showInspect = false"
  />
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
  background: var(--fg-faint);
}

.gauge i.gauge--warn {
  background: var(--warn);
}

.gauge i.gauge--danger {
  background: var(--danger);
}

/* Color alone never carries the verdict: the tag spells it out beside the gauge. */
.pressure-tag {
  font-family: var(--font-cond);
  font-size: var(--text-nano);
  font-weight: var(--weight-semibold);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  border: 1px solid;
  border-radius: var(--radius-xs);
  padding: 1px var(--space-1-5);
  margin-left: var(--space-1-5);
}

.pressure-tag.warn {
  color: var(--warn-fg);
  background: var(--warn-bg);
  border-color: var(--warn-border);
}

.pressure-tag.danger {
  color: var(--danger-fg);
  background: var(--danger-bg);
  border-color: var(--danger-border);
}

.ncard-stats {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: var(--space-2) var(--space-3);
  font-size: var(--text-sm);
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

.qa {
  display: flex;
  align-items: center;
  gap: var(--space-1);
}
</style>
