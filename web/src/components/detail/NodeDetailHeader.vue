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
import { Box, FileJson, HardDrive, Search, ScrollText, Trash2, WifiOff } from '@lucide/vue'
import type { Node } from '@/api/nodes'
import type { Problem } from '@/api/problems'
import { useRelativeTime } from '@/composables/useTimeFormat'
import { NO_VALUE } from '@/lib/statsFormat'
import AgentPill from '@/components/AgentPill.vue'
import ActionBtn from '@/components/detail/ActionBtn.vue'
import DetailActionBar from '@/components/detail/DetailActionBar.vue'

const props = defineProps<{
  node: Node
  isOffline: boolean
  isLeader: boolean
  /** The agent's last heartbeat, or the node's last sighting when no agent answers for it. */
  heartbeatAt: string | null
  /** The disk-pressure verdict the problems projection reported, if it reported one. */
  pressure: Problem['severity'] | undefined
  agentLogsUnavailable: boolean
  agentLogsReason: string
  pruneNotAdmin: boolean
  pruneRunning: boolean
  runPruneDisabledReason: string
}>()

const emit = defineEmits<{
  inspect: []
  prunePreview: []
  runPrune: []
  viewContainers: []
  agentLogs: []
}>()

const { t } = useI18n()

type AgentStatus = 'online' | 'degraded' | 'offline'
function toAgentStatus(s: string | null | undefined): AgentStatus {
  if (s === 'online' || s === 'degraded' || s === 'offline') return s

  return 'offline'
}

// Counted in seconds on a clock of its own: the node is refetched far less often than this moves.
const heartbeatAgo = useRelativeTime(() => props.heartbeatAt, { seconds: true })
</script>

<template>
  <div class="nd-head">
    <div class="head-main">
      <h1 class="detail-title">
        {{ node.hostname }}
        <AgentPill
          :status="toAgentStatus(node.agentStatus)"
          :pulse="node.agentStatus === 'online'"
        />
        <span
          v-if="isLeader"
          class="leadtag"
        >{{ t('nodes.detail.role.leader') }}</span>
        <span
          v-if="pressure"
          class="disktag"
          :class="pressure"
          :title="pressure === 'danger'
            ? t('nodes.card.diskPressure.dangerTitle')
            : t('nodes.card.diskPressure.warnTitle')"
        >
          <HardDrive
            :size="12"
            :stroke-width="1.75"
          />
          {{ t('nodes.detail.diskPressure') }}
        </span>
      </h1>
      <div class="meta">
        <span>{{ node.role === 'manager' ? t('nodes.detail.role.manager') : t('nodes.detail.role.worker') }}</span>
        <span class="faint">·</span>
        <!-- eslint-disable-next-line @intlify/vue-i18n/no-raw-text -->
        <span>Docker <span class="mono">{{ node.engineVersion }}</span></span>
        <span class="faint">·</span>
        <span>{{ t('nodes.detail.heartbeat') }} <span class="mono">{{ heartbeatAgo ?? NO_VALUE }}</span></span>
      </div>
    </div>
  </div>

  <!-- Offline banner -->
  <div
    v-if="isOffline"
    class="banner warn"
  >
    <span class="x">
      <WifiOff
        :size="17"
        :stroke-width="1.75"
      />
    </span>
    <div class="body">
      {{ t('nodes.detail.offlineBanner', { relative: heartbeatAgo ?? NO_VALUE }) }}
    </div>
  </div>

  <!-- Action bar: on a phone, the bottom-sheet action menu every detail page uses (nodes.md, Mobile
       and Responsive), with Inspect kept above the thumb because it changes nothing. -->
  <DetailActionBar :label="t('nodes.detail.actionsAriaLabel', { name: node.hostname })">
    <template #primary>
      <ActionBtn
        :icon="FileJson"
        :label="t('nodes.detail.action.inspect')"
        :title="t('nodes.detail.action.inspectTitle')"
        @click="emit('inspect')"
      />
    </template>

    <span class="detail-actionbar__wide-copy">
      <ActionBtn
        :icon="FileJson"
        :label="t('nodes.detail.action.inspect')"
        :title="t('nodes.detail.action.inspectTitle')"
        @click="emit('inspect')"
      />
    </span>

    <!-- Prune preview -->
    <ActionBtn
      :icon="Search"
      :label="t('nodes.detail.action.prunePreview')"
      :disabled="isOffline || pruneNotAdmin"
      :reason="isOffline ? t('nodes.detail.action.inspectOfflineTitle') : t('common.adminRequired')"
      tip-start
      @click="emit('prunePreview')"
    />

    <!-- Run prune — the node-scoped sibling of the prune job's manual trigger (v0.7). -->
    <ActionBtn
      :icon="Trash2"
      :label="t('nodes.detail.action.runPrune')"
      :disabled="isOffline || pruneNotAdmin || pruneRunning"
      :reason="runPruneDisabledReason"
      @click="emit('runPrune')"
    />

    <!-- View containers -->
    <ActionBtn
      :icon="Box"
      :label="t('nodes.detail.action.viewContainers')"
      :title="t('nodes.detail.action.viewContainers')"
      @click="emit('viewContainers')"
    />

    <!-- View agent logs: the agent's own output, which needs only its session, so a degraded
         agent (Docker unreachable) still serves it. -->
    <ActionBtn
      :icon="ScrollText"
      :label="t('nodes.detail.action.viewAgentLogs')"
      :disabled="agentLogsUnavailable"
      :reason="agentLogsReason"
      tip-end
      @click="emit('agentLogs')"
    />
  </DetailActionBar>
</template>

<style scoped>
.nd-head {
  display: flex;
  align-items: flex-start;
  gap: var(--space-4);
  line-height: normal;
}

.head-main {
  flex: 1;
}

.detail-title {
  font-size: var(--text-3xl);
  font-weight: var(--weight-semibold);
  color: var(--fg);
  margin: 0;
  letter-spacing: -0.01em;
  display: flex;
  align-items: center;
  gap: var(--space-3);
  flex-wrap: wrap;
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
  padding: var(--space-0-5) var(--space-2);
}

.meta {
  display: flex;
  align-items: center;
  gap: var(--space-2-5);
  flex-wrap: wrap;
  margin-top: var(--space-2);
  font-size: var(--text-sm);
  color: var(--fg-muted);
}

.mono {
  font-family: var(--font-mono);
}

.faint {
  color: var(--fg-faint);
}

.banner {
  display: flex;
  align-items: flex-start;
  gap: var(--space-3);
  padding: var(--space-3) var(--space-4);
  border-radius: var(--radius-md);
  font-size: var(--text-sm);
  line-height: 1.5;
}

.banner.warn {
  background: var(--warn-bg);
  border: 1px solid var(--warn-border);
  color: var(--warn-fg);
}

.banner .x {
  flex: none;
  margin-top: 1px;
}

.disktag {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1);
  font-family: var(--font-cond);
  font-size: var(--text-nano);
  font-weight: var(--weight-semibold);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  border: 1px solid;
  border-radius: var(--radius-xs);
  padding: var(--space-0-5) var(--space-2);
}

.disktag.warn {
  color: var(--warn-fg);
  background: var(--warn-bg);
  border-color: var(--warn-border);
}

.disktag.danger {
  color: var(--danger-fg);
  background: var(--danger-bg);
  border-color: var(--danger-border);
}
</style>
