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
import { computed, type Component } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  ArrowUpRight,
  Ban,
  CircleStop,
  Dot,
  FileJson,
  Play,
  RefreshCw,
  RotateCw,
  ScanSearch,
  ShieldCheck,
  ShieldOff,
  SkipForward,
  TerminalSquare,
  Trash2,
} from '@lucide/vue'
import type { RouteLocationRaw } from 'vue-router'
import type { AuditEvent } from '@/api/audit'
import type { components } from '@/api/types.gen'
import RelTime from './RelTime.vue'
import { useAuditDetailText } from '@/composables/useAuditOutcomePhrase'
import { useAuditResultLabel } from '@/composables/useAuditResultLabel'

const { t } = useI18n()

const auditResultLabel = useAuditResultLabel()

const props = defineProps<{
  event: AuditEvent
  compact?: boolean
}>()

// Keyed by the API's AuditAction enum, so an action the controller can record and this map lacks
// fails the typecheck instead of rendering as a dot. The event's own action stays an open string: a
// newer controller's action still renders, with the dot.
const ACT_ICON: Record<components['schemas']['AuditAction'], Component> = {
  'container.restart': RotateCw,
  'container.stop': CircleStop,
  'container.remove': Trash2,
  'service.restart': RotateCw,
  'service.remove': Trash2,
  'service.image_digest_refresh': RefreshCw,
  'compose.image_digest_refresh': RefreshCw,
  'refresh.skipped': SkipForward,
  'node.prune': Trash2,
  'network.remove': Trash2,
  'volume.remove': Trash2,
  'config.remove': Trash2,
  'secret.remove': Trash2,
  'prune.protect_override': ShieldOff,
  'job.run': Play,
  // A dry run previews: the prune preview and the image scan change nothing.
  'job.dry_run': ScanSearch,
  'job.skip': SkipForward,
  'terminal.start': TerminalSquare,
  'terminal.attach': TerminalSquare,
  'terminal.detach': TerminalSquare,
  'terminal.end_requested': TerminalSquare,
  'terminal.end': TerminalSquare,
  'agent.revoke': Ban,
  'quarantine.acknowledge': ShieldCheck,
  // Historical rows: inspects and inventory refreshes are no longer audited.
  'inspect.container': FileJson,
  'inspect.service': FileJson,
  'inspect.node': FileJson,
  'inspect.network': FileJson,
  'inspect.volume': FileJson,
  'inspect.config': FileJson,
  'inspect.secret': FileJson,
  'inventory.refresh': RefreshCw,
}

const iconComponent = computed(
  () => (ACT_ICON as Partial<Record<string, Component>>)[props.event.action] ?? Dot,
)

const iconClass = computed(() => {
  switch (props.event.result) {
    case 'success': return 'act-ic--ok'
    case 'failure': return 'act-ic--danger'
    // Neutral, not amber: an unresolved outcome is an absence of knowledge, and colouring it like
    // a warning would suggest the action degraded rather than that nobody knows what it did.
    case 'indeterminate': return 'act-ic--unknown'
    default: return 'act-ic--warn'
  }
})

// The icon's colour is not the only carrier of the result — it is also its accessible name.
const resultLabel = computed(() => auditResultLabel(props.event.result))

const detailText = useAuditDetailText()

// The same chain the node events card reads, so a row says the same thing wherever it is listed.
const detail = computed(() => detailText(props.event))

// The jump opens the event's SUBJECT, when that subject has a page of its own: a job with a run
// goes to its run report (maintenance.md §10.7), a service to its workload, a container or a node
// to its detail. Anything else — an agent token, a registry, a job with no run — has no route, and
// the cell stays empty rather than offering a link back to the list the row is already in.
const jumpTarget = computed<{ to: RouteLocationRaw, label: string } | null>(() => {
  const { targetType, targetId, targetName, runId } = props.event
  const name = targetName ?? targetId

  // A preview's event carries no run ID, since its run is never saved (QA-164).
  if (targetType === 'job' && runId) {
    return {
      to: { path: `/maintenance/${targetId}`, query: { runId } },
      label: t('activity.list.viewRunReport'),
    }
  }

  switch (targetType) {
    case 'service':
    case 'compose_service':
      return { to: `/workloads/${targetId}`, label: t('activity.list.openWorkload', { name }) }
    case 'container':
      return { to: `/containers/${targetId}`, label: t('activity.list.openContainer', { name }) }
    case 'node':
      return { to: `/nodes/${targetId}`, label: t('activity.list.openNode', { name }) }
    default:
      return null
  }
})
</script>

<template>
  <div class="act-row">
    <RelTime
      class="act-t"
      :value="event.startedAt"
    />
    <span
      class="act-ic"
      :class="iconClass"
      role="img"
      :title="resultLabel"
      :aria-label="resultLabel"
    >
      <component
        :is="iconComponent"
        :size="14"
        :stroke-width="1.75"
        aria-hidden="true"
      />
    </span>
    <span class="act-actor">{{ event.actor }}</span>
    <span class="act-action">{{ event.action }}</span>
    <span class="act-target">{{ event.targetName ?? event.targetId }}</span>
    <span class="act-detail">{{ detail }}</span>
    <template v-if="!compact">
      <RouterLink
        v-if="jumpTarget"
        :to="jumpTarget.to"
        class="act-jump"
        :title="jumpTarget.label"
        :aria-label="jumpTarget.label"
      >
        <ArrowUpRight
          :size="13"
          :stroke-width="1.75"
          aria-hidden="true"
        />
      </RouterLink>
      <!-- Holds the column open so the rows below stay aligned. -->
      <span v-else />
    </template>
  </div>
</template>

<style scoped>
.act-row {
  display: grid;
  grid-template-columns: 124px 26px 84px 168px 110px 1fr auto;
  align-items: center;
  gap: var(--space-2-5);
  padding: calc(var(--density-cell-padding-y) - var(--space-0-5)) var(--space-4);
  border-bottom: 1px solid var(--border-subtle);
  font-size: var(--text-sm);
}

.act-row:last-child {
  border-bottom: none;
}

.act-t {
  color: var(--fg-faint);
  font-size: var(--text-caption);
  font-family: var(--font-mono);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.act-ic {
  width: 24px;
  height: 24px;
  border-radius: var(--radius-sm);
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}

.act-ic--ok {
  color: var(--ok);
  background: var(--ok-bg);
}

.act-ic--danger {
  color: var(--danger);
  background: var(--danger-bg);
}

.act-ic--warn {
  color: var(--warn);
  background: var(--warn-bg);
}

.act-ic--unknown {
  color: var(--fg-subtle);
  background: var(--surface-2);
}

.act-actor {
  color: var(--fg-muted);
  font-weight: var(--weight-semibold);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.act-action {
  font-family: var(--font-mono);
  font-size: var(--text-caption);
  color: var(--fg);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.act-target {
  font-weight: var(--weight-semibold);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.act-detail {
  color: var(--fg-subtle);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

@media (max-width: 768px) {
  .act-row {
    grid-template-columns: auto 1fr;
    grid-auto-rows: auto;
    gap: var(--space-1) var(--space-2-5);
    padding: var(--space-3) var(--space-3-5);
  }

  .act-t {
    grid-column: 2;
    font-size: var(--text-caption);
  }

  .act-ic {
    grid-row: 1 / span 2;
  }

  .act-actor,
  .act-action,
  .act-target {
    grid-column: 2;
  }

  .act-detail {
    grid-column: 2;
    white-space: normal;
  }

  .act-jump {
    display: none;
  }
}
</style>
