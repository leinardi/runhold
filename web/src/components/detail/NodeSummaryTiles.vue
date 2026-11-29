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
import { useI18n } from 'vue-i18n'
import { Cpu } from '@lucide/vue'
import type { Node } from '@/api/nodes'
import { formatBytes } from '@/lib/pruneFormat'
import { formatMemorySize, formatUsedOfTotal, NO_VALUE } from '@/lib/statsFormat'
import { useRelativeTime } from '@/composables/useTimeFormat'
import AgentPill from '@/components/AgentPill.vue'

const props = defineProps<{
  node: Node
  /** True once the agent is offline: its last host reading stopped being true with its heartbeat. */
  readingStale: boolean
  /** The agent's last heartbeat, or the node's last sighting when no agent answers for it. */
  heartbeatAt: string | null
  diskUsedBytes: number | null
  diskTotalBytes: number | null
  reclaimableBytes: number | null
}>()

const { t } = useI18n()

type AgentStatus = 'online' | 'degraded' | 'offline'
function toAgentStatus(s: string | null | undefined): AgentStatus {
  if (s === 'online' || s === 'degraded' || s === 'offline') return s

  return 'offline'
}

// Counted in seconds on a clock of its own: the node is refetched far less often than this moves.
const lastSeenAgo = useRelativeTime(() => props.heartbeatAt, { seconds: true })
</script>

<template>
  <div class="nd-grid">
    <div class="sumcard">
      <div class="k">
        {{ t('nodes.detail.sumcard.agent') }}
      </div>
      <div class="v">
        <AgentPill
          :status="toAgentStatus(node.agentStatus)"
          :pulse="node.agentStatus === 'online'"
        />
      </div>
      <div class="sub">
        {{ t('nodes.detail.sumcard.lastSeen', { relative: lastSeenAgo ?? NO_VALUE }) }}
      </div>
    </div>
    <div class="sumcard">
      <div class="k">
        {{ t('nodes.detail.sumcard.dockerEngine') }}
      </div>
      <div class="v mono summary-small">
        {{ node.engineVersion }}
      </div>
      <div class="sub">
        {{ node.addr ?? '—' }}
      </div>
    </div>
    <div class="sumcard">
      <div class="k">
        {{ t('nodes.detail.sumcard.swarmRole') }}
      </div>
      <div class="v">
        <!-- eslint-disable-next-line @intlify/vue-i18n/no-raw-text -->
        {{ node.role === 'manager' ? t('nodes.detail.role.managerLabel') : t('nodes.detail.role.workerLabel') }}{{ node.managerStatus === 'leader' ? ' · ' + t('nodes.detail.role.leader') : '' }}
      </div>
      <div class="sub">
        {{ t('nodes.detail.sumcard.availability', { value: node.availability }) }}
      </div>
    </div>
    <!-- One capacity tile rather than separate CPU and memory columns: they are one fact about
         the host, and they arrive together. -->
    <div class="sumcard">
      <div class="k">
        {{ t('nodes.detail.sumcard.capacity') }}
      </div>
      <div class="v mono summary-small">
        <Cpu
          :size="14"
          :stroke-width="1.75"
          class="cap-ico"
        />
        {{ t('nodes.detail.sumcard.vcpu', { n: node.cpuCount ?? '—' }) }}
      </div>
      <div class="sub">
        {{ t('nodes.detail.sumcard.ram', { total: formatMemorySize(node.memBytes) }) }}
      </div>
    </div>
    <div class="sumcard">
      <div
        class="k"
        :title="t('nodes.detail.sumcard.diskReclaimableHint')"
      >
        {{ t('nodes.detail.sumcard.diskReclaimable') }}
      </div>
      <div
        class="v mono summary-small"
        :class="{ 'disk-v--stale': readingStale, 'disk-v--reclaimable': !readingStale && reclaimableBytes !== null }"
      >
        {{ reclaimableBytes === null ? '—' : formatBytes(reclaimableBytes) }}
      </div>
      <div class="sub">
        {{
          readingStale
            ? t('nodes.detail.sumcard.diskUnknown')
            : diskUsedBytes !== null && diskTotalBytes !== null
              ? t('nodes.detail.sumcard.diskUsed', formatUsedOfTotal(diskUsedBytes, diskTotalBytes))
              : t('nodes.detail.sumcard.diskPending')
        }}
      </div>
    </div>
  </div>
</template>

<style scoped>
.nd-grid {
  display: grid;
  grid-template-columns: repeat(5, 1fr);
  gap: var(--space-3);
}

@media (max-width: 1024px) {
  .nd-grid {
    grid-template-columns: repeat(2, 1fr);
  }
}

.cap-ico {
  display: inline;
  vertical-align: -2px;
  color: var(--fg-subtle);
}

.sumcard {
  background: var(--surface-1);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
  padding: var(--space-3-5) var(--space-4);
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
}

.sumcard .k {
  font-family: var(--font-cond);
  font-size: var(--text-nano);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  color: var(--fg-faint);
}

.sumcard .v {
  font-size: var(--text-lg);
  font-weight: var(--weight-semibold);
  color: var(--fg);
}

.sumcard .sub {
  font-size: var(--text-caption);
  color: var(--fg-subtle);
}

.summary-small {
  font-size: var(--text-base);
}

.mono {
  font-family: var(--font-mono);
}

/* Reclaimable space is an opportunity, not a fault: it reads in the warn family because it is
   worth acting on, and greys out when the agent that measured it is gone. */
.disk-v--reclaimable {
  color: var(--warn-fg);
}

.disk-v--stale {
  color: var(--fg-faint);
}
</style>
