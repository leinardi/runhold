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
import { computed } from 'vue'
import { ArrowRight, Boxes, Container, Radio, Server } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import { useSession } from '@/composables/useSession'

const props = defineProps<{
  nodeCount: number
  workloadCount: number
  runningContainers: number
  totalContainers: number
  onlineAgents: number
  totalAgents: number
}>()

const { t } = useI18n()
const { isAdmin } = useSession()

// Each tile is a link to the list it counts. Agents go to Settings > Agents: it is the one list with
// a row for every agent the tile counts, including one that never bound to a node and so has no row
// on Nodes. Settings > Agents is admin-only, so a viewer's tile goes to Nodes, where each bound
// agent's state is shown on its node.
const tiles = computed(() => [
  {
    key: 'nodes',
    to: '/nodes',
    icon: Server,
    label: t('nodes.page.heading'),
    value: String(props.nodeCount),
    hint: t('dashboard.inventory.hint.nodes'),
  },
  {
    key: 'workloads',
    to: '/workloads',
    icon: Boxes,
    label: t('workloads.page.heading'),
    value: String(props.workloadCount),
    hint: t('dashboard.inventory.hint.workloads'),
  },
  {
    key: 'containers',
    to: '/containers',
    icon: Container,
    label: t('containers.page.heading'),
    // Exception-first: healthy over total, not a bare running count.
    value: `${props.runningContainers} / ${props.totalContainers}`,
    hint: t('dashboard.inventory.hint.containers'),
  },
  {
    key: 'agents',
    to: isAdmin.value ? '/settings?section=agents' : '/nodes',
    icon: Radio,
    label: t('common.field.agents'),
    value: `${props.onlineAgents} / ${props.totalAgents}`,
    hint: isAdmin.value ? t('dashboard.inventory.hint.agents') : t('dashboard.inventory.hint.agentsOnNodes'),
  },
])
</script>

<template>
  <div
    class="inv-strip"
    role="group"
    :aria-label="t('dashboard.inventory.label')"
  >
    <RouterLink
      v-for="tile in tiles"
      :key="tile.key"
      class="inv-item"
      :to="tile.to"
      :title="tile.hint"
      :aria-label="t('dashboard.inventory.tileAriaLabel', {
        label: tile.label,
        value: tile.value,
        hint: tile.hint,
      })"
    >
      <span class="ik">
        <component
          :is="tile.icon"
          :size="13"
          aria-hidden="true"
        />{{ tile.label }}
        <ArrowRight
          class="inv-go"
          :size="12"
          aria-hidden="true"
        />
      </span>
      <span class="iv">{{ tile.value }}</span>
    </RouterLink>
  </div>
</template>

<style scoped>
.inv-strip {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(130px, 1fr));
  gap: var(--space-2-5);
  margin-bottom: var(--density-section-gap);
  max-width: 680px;
}

.inv-item {
  display: flex;
  flex-direction: column;
  gap: var(--space-1-5);
  text-align: left;
  text-decoration: none;
  background: var(--surface-1);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
  padding: var(--density-cell-padding-y) var(--space-3-5);
  transition:
    background var(--dur-fast) var(--ease-out),
    border-color var(--dur-fast) var(--ease-out);
}

.inv-item:hover {
  background: var(--surface-2);
  border-color: var(--border-default);
}

.inv-item:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: 2px;
}

/* The chevron is a hint that the tile leads somewhere, revealed on hover and focus rather than
   sitting there permanently — four of them at rest would read as four unread badges. */
.inv-item .inv-go {
  margin-left: auto;
  opacity: 0;
  color: var(--fg-faint);
  transition:
    opacity var(--dur-fast) var(--ease-out),
    transform var(--dur-fast) var(--ease-out);
}

.inv-item:hover .inv-go,
.inv-item:focus-visible .inv-go {
  opacity: 1;
  transform: translateX(2px);
}

.inv-item .ik {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  font-family: var(--font-cond);
  font-size: var(--text-nano);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  color: var(--fg-faint);
}

.inv-item .iv {
  font-family: var(--font-mono);
  font-size: var(--text-xl);
  font-weight: var(--weight-semibold);
  font-variant-numeric: tabular-nums;
  color: var(--fg);
  line-height: 1.1;
}
</style>
