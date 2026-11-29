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

<!--
  PrunePlanCategories — the five-category breakdown shared by the prune job's dry-run sheet
  (cluster-wide aggregate) and the node detail "Prune preview" section (single node), per
  ui/maintenance.md and ui/nodes.md. A category tile is dimmed when the policy left it disabled
  (absent from the result) — never hidden, so operators can see what a policy change would add.
-->

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Box, HardDrive, Network, Database, Layers } from '@lucide/vue'
import type { PruneResult } from '@/api/maintenance'
import { formatBytes } from '@/lib/pruneFormat'

const props = defineProps<{
  result: PruneResult | null | undefined
}>()

const { t } = useI18n()

// The categories whose bytes are a floor (QA-135): an image counts only what no other image
// shares, and the build cache only what is neither shared nor in use.
const FLOORS = new Set<string>(['images', 'buildCache'])

const CATEGORIES = [
  { key: 'containers', icon: Box },
  { key: 'images', icon: Layers },
  { key: 'networks', icon: Network },
  { key: 'volumes', icon: Database },
  { key: 'buildCache', icon: HardDrive },
] as const

function categoryLabel(key: (typeof CATEGORIES)[number]['key']): string {
  switch (key) {
    case 'containers': return t('maintenance.prune.category.containers')
    case 'images': return t('maintenance.prune.category.images')
    case 'networks': return t('maintenance.prune.category.networks')
    case 'volumes': return t('maintenance.prune.category.volumes')
    case 'buildCache': return t('maintenance.prune.category.buildCache')
  }
}

const tiles = computed(() => CATEGORIES.map(cat => ({
  ...cat,
  label: categoryLabel(cat.key),
  entry: props.result?.[cat.key],
})))
</script>

<template>
  <div class="prune-grid">
    <div
      v-for="tile in tiles"
      :key="tile.key"
      class="prune-tile"
      :class="{ 'prune-tile--off': !tile.entry }"
    >
      <component
        :is="tile.icon"
        :size="16"
        :stroke-width="1.75"
        class="pt-ic"
      />
      <div class="pt-label">
        {{ tile.label }}
      </div>
      <div
        v-if="tile.entry"
        class="pt-value"
      >
        <span class="mono">{{ tile.entry.count }}</span>
        <span class="pt-size mono">{{ FLOORS.has(tile.key) ? t('maintenance.prune.category.atLeast', { size: formatBytes(tile.entry.spaceReclaimed) }) : formatBytes(tile.entry.spaceReclaimed) }}</span>
        <span
          v-if="tile.entry.protectedSkipped"
          class="pt-protected"
        >
          {{ t('maintenance.prune.category.protectedSkipped', { n: tile.entry.protectedSkipped }, tile.entry.protectedSkipped) }}
        </span>
      </div>
      <div
        v-else
        class="pt-value pt-value--off"
      >
        {{ t('maintenance.prune.category.excluded') }}
      </div>
    </div>
  </div>
</template>

<style scoped>
.prune-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(120px, 1fr));
  gap: var(--space-2-5);
}

.prune-tile {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--space-1);
  padding: var(--space-3);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
  background: var(--surface-2);
}

.prune-tile--off {
  opacity: 0.55;
}

.pt-ic {
  color: var(--fg-subtle);
}

.pt-label {
  font-size: var(--text-caption);
  color: var(--fg-muted);
  font-weight: var(--weight-medium);
}

.pt-value {
  display: flex;
  flex-direction: column;
  font-size: var(--text-sm);
  color: var(--fg);
}

.pt-size {
  font-size: var(--text-caption);
  color: var(--fg-subtle);
}

.pt-protected {
  font-size: var(--text-micro);
  color: var(--warn-fg);
}

.pt-value--off {
  font-size: var(--text-caption);
  color: var(--fg-faint);
}

.mono {
  font-family: var(--font-mono);
}
</style>
