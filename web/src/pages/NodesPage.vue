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
import { ref, computed, useTemplateRef, type ComponentPublicInstance } from 'vue'
import { useI18n } from 'vue-i18n'
import { useQuery } from '@tanstack/vue-query'
import { FilterX } from '@lucide/vue'
import { nodeKeys, listNodes } from '@/api/nodes'
import NodeCard from '@/components/NodeCard.vue'
import SkeletonCard from '@/components/SkeletonCard.vue'
import EmptyState from '@/components/EmptyState.vue'
import SearchInput from '@/components/SearchInput.vue'
import FilterChip from '@/components/FilterChip.vue'
import { useListRowFocus, SHORTCUT_ROW_ATTR } from '@/composables/useListRowFocus'
import { useNodeDiskPressure } from '@/composables/useProblems'
import { useShortcutContext } from '@/composables/useShortcutContext'

const { t } = useI18n()

type AgentFilter = 'all' | 'online' | 'offline'

const searchQuery = ref('')
const agentFilter = ref<AgentFilter>('all')

// One projection answers for the whole grid: the cards render the verdict, the page fetches it.
const { severityFor: diskPressureFor } = useNodeDiskPressure()

const { data, isPending, isError } = useQuery({
  queryKey: nodeKeys.list(),
  queryFn: ({ signal }) => listNodes({}, signal),
})

const nodes = computed(() => data.value ?? [])

const filtered = computed(() => {
  let list = nodes.value

  if (searchQuery.value.trim()) {
    const q = searchQuery.value.trim().toLowerCase()
    list = list.filter(
      (n) =>
        n.hostname.toLowerCase().includes(q) ||
        (n.addr ?? '').toLowerCase().includes(q) ||
        n.role.toLowerCase().includes(q),
    )
  }

  if (agentFilter.value === 'online') {
    list = list.filter((n) => n.agentStatus === 'online')
  } else if (agentFilter.value === 'offline') {
    list = list.filter((n) => n.agentStatus !== 'online')
  }

  return list
})

// No `open`: a card is a role="button" and owns Enter itself — see WorkloadsPage.
const { rowTabIndex } = useListRowFocus({
  rows: () => filtered.value.map((node) => node.nodeId),
})

// `/` lands in this page's own filter rather than the command palette.
const searchRef = useTemplateRef<ComponentPublicInstance>('searchRef')
useShortcutContext().registerSearchInput(
  () => searchRef.value?.$el?.querySelector('input') ?? null,
)

const tallies = computed(() => ({
  all: nodes.value.length,
  online: nodes.value.filter((n) => n.agentStatus === 'online').length,
  offline: nodes.value.filter((n) => n.agentStatus !== 'online').length,
}))

function clearFilters() {
  searchQuery.value = ''
  agentFilter.value = 'all'
}
</script>

<template>
  <div class="nodes">
    <div class="page-head">
      <div>
        <h1>{{ t('nodes.page.heading') }}</h1>
        <p class="sub">
          {{ t('nodes.page.sub') }}
        </p>
      </div>
    </div>

    <div
      class="filterbar"
      role="group"
      :aria-label="t('nodes.page.filterAriaLabel')"
    >
      <SearchInput
        ref="searchRef"
        v-model="searchQuery"
        :placeholder="t('nodes.page.searchPlaceholder')"
        variant="filter"
        :max-width="240"
      />

      <div class="filter-chips">
        <FilterChip
          :active="agentFilter === 'all'"
          :count="tallies.all"
          @click="agentFilter = 'all'"
        >
          {{ t('nodes.page.filter.all') }}
        </FilterChip>
        <FilterChip
          :active="agentFilter === 'online'"
          :count="tallies.online"
          @click="agentFilter = 'online'"
        >
          {{ t('nodes.page.filter.online') }}
        </FilterChip>
        <FilterChip
          :active="agentFilter === 'offline'"
          :count="tallies.offline"
          @click="agentFilter = 'offline'"
        >
          {{ t('nodes.page.filter.offline') }}
        </FilterChip>
      </div>

      <span class="fb-count">{{ filtered.length }} {{ t('common.of') }} {{ nodes.length }}</span>
    </div>

    <template v-if="isPending">
      <div class="cardgrid">
        <SkeletonCard
          v-for="i in 3"
          :key="i"
        />
      </div>
    </template>

    <div
      v-else-if="isError"
      class="nodes__error"
    >
      {{ t('nodes.page.error') }}
    </div>

    <template v-else-if="filtered.length">
      <div
        class="cardgrid"
        role="list"
        :aria-label="t('nodes.page.listAriaLabel')"
      >
        <NodeCard
          v-for="node in filtered"
          :key="node.nodeId"
          :node="node"
          :disk-pressure="diskPressureFor(node.nodeId)"
          v-bind="{ [SHORTCUT_ROW_ATTR]: node.nodeId }"
          :tabindex="rowTabIndex(node.nodeId)"
        />
      </div>
    </template>

    <EmptyState
      v-else
      :heading="t('nodes.page.empty.noMatch.heading')"
      :cta-label="t('nodes.page.empty.noMatch.cta')"
      @cta="clearFilters"
    >
      <template #icon>
        <FilterX :size="20" />
      </template>
    </EmptyState>
  </div>
</template>

<style scoped>
.nodes {
  display: flex;
  flex-direction: column;
}

.page-head {
  margin-bottom: var(--space-5);
  line-height: normal;
}

.page-head h1 {
  font-size: var(--text-3xl);
  font-weight: var(--weight-semibold);
  color: var(--fg);
  margin: 0;
  letter-spacing: -0.01em;
}

.sub {
  font-size: var(--text-sm);
  color: var(--fg-subtle);
  margin: 0;
}

.filterbar {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  margin-bottom: var(--space-3-5);
  flex-wrap: wrap;
}

.filter-chips {
  display: flex;
  gap: var(--space-2);
}

.fb-count {
  font-size: var(--text-caption);
  color: var(--fg-faint);
  margin-left: auto;
}

.cardgrid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(340px, 100%), 1fr));
  gap: var(--space-3-5);
}

.nodes__error {
  color: var(--danger);
  font-size: var(--text-sm);
}
</style>
