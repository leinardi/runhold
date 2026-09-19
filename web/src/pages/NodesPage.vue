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
import { computed, ref, useTemplateRef, type ComponentPublicInstance } from 'vue'
import { useI18n } from 'vue-i18n'
import { useQuery } from '@tanstack/vue-query'
import { FilterX, Server } from '@lucide/vue'
import { nodeKeys, listNodes } from '@/api/nodes'
import NodeCard from '@/components/NodeCard.vue'
import SkeletonCard from '@/components/SkeletonCard.vue'
import EmptyState from '@/components/EmptyState.vue'
import SearchInput from '@/components/SearchInput.vue'
import FilterBar from '@/components/FilterBar.vue'
import QuickFilters from '@/components/QuickFilters.vue'
import FacetChip from '@/components/FacetChip.vue'
import SortChip from '@/components/SortChip.vue'
import { facetOptions } from '@/lib/facets'
import { sortCards, type SortSpec } from '@/lib/sortCards'
import { useListRowFocus, SHORTCUT_ROW_ATTR } from '@/composables/useListRowFocus'
import { useNodeDiskPressure } from '@/composables/useProblems'
import { useShortcutContext } from '@/composables/useShortcutContext'
import { useResourceFilters } from '@/composables/useResourceFilters'

const { t } = useI18n()

type AgentFilter = 'all' | 'online' | 'offline'

// '' is "no role filter" — the same empty-string convention every facet uses.
const {
  searchQuery,
  facets: { agent: agentFilter, role: roleFilter },
  hasFilters: isFiltered,
  clearFilters,
} = useResourceFilters({ facets: { agent: 'all' as AgentFilter, role: '' }, trimSearch: true })

// One projection answers for the whole grid: the cards render the verdict, the page fetches it.
const { severityFor: diskPressureFor } = useNodeDiskPressure()

const { data, isPending, isError } = useQuery({
  queryKey: nodeKeys.list(),
  queryFn: ({ signal }) => listNodes({}, signal),
})

const nodes = computed(() => data.value ?? [])

type Node = (typeof nodes.value)[number]

// One predicate per control, so a facet's counts can be taken against the OTHER active filters
// rather than against the unfiltered list — a menu should never offer a value that returns nothing
// from where the operator is standing.
function matchesSearch(n: Node): boolean {
  const q = searchQuery.value.trim().toLowerCase()
  if (!q) return true

  return (
    n.hostname.toLowerCase().includes(q) ||
    (n.addr ?? '').toLowerCase().includes(q) ||
    n.role.toLowerCase().includes(q)
  )
}

function matchesAgent(n: Node): boolean {
  if (agentFilter.value === 'online') return n.agentStatus === 'online'
  if (agentFilter.value === 'offline') return n.agentStatus !== 'online'

  return true
}

function matchesRole(n: Node): boolean {
  return roleFilter.value === '' || n.role === roleFilter.value
}

// Presentation order, kept outside useResourceFilters: a sort is not narrowing, so Clear filters
// leaves it alone (lib/sortCards.ts).
const sort = ref('attention')

// An offline agent never sits below a healthy node. The pressure tier reads the same verdict the
// card's pressure tag renders, so a card's position always agrees with the badge it shows.
function attentionTier(n: Node): number {
  if (n.agentStatus === 'offline') return 0
  if (n.agentStatus !== 'online') return 1

  return diskPressureFor(n.nodeId) ? 2 : 3
}

// An offline node's disk reading is frozen, not zero, and the card shows none — it sorts last.
function liveTelemetry(n: Node) {
  return n.agentStatus === 'offline' ? undefined : n.telemetry
}

const NODE_SORTS: Record<string, SortSpec<Node>> = {
  attention: { tier: attentionTier },
  name: {},
  disk: { key: (n) => liveTelemetry(n)?.diskUsedPercent ?? null, dir: -1 },
  reclaim: { key: (n) => liveTelemetry(n)?.reclaimableBytes ?? null, dir: -1 },
  // null is an uncounted node, not an empty one — it sorts last.
  containers: { key: (n) => n.containerCount ?? null, dir: -1 },
}

const sortOptions = computed(() => [
  { value: 'attention', label: t('nodes.page.sort.attention') },
  { value: 'name', label: t('nodes.page.sort.name') },
  { value: 'disk', label: t('nodes.page.sort.disk') },
  { value: 'reclaim', label: t('nodes.page.sort.reclaim') },
  { value: 'containers', label: t('nodes.page.sort.containers') },
])

const filtered = computed(() =>
  sortCards(
    nodes.value.filter((n) => matchesSearch(n) && matchesAgent(n) && matchesRole(n)),
    NODE_SORTS[sort.value] ?? NODE_SORTS.attention,
    (n) => n.hostname,
  ),
)

// No `open`: a card is a role="button" and owns Enter itself — see WorkloadsPage.
const { rowTabIndex } = useListRowFocus({
  rows: () => filtered.value.map((node) => node.nodeId),
})

// `/` lands in this page's own filter rather than the command palette.
const searchRef = useTemplateRef<ComponentPublicInstance>('searchRef')
useShortcutContext().registerSearchInput(
  () => searchRef.value?.$el?.querySelector('input') ?? null,
)

// The quick-filter axis counts against everything except itself.
const forAxis = computed(() => nodes.value.filter((n) => matchesSearch(n) && matchesRole(n)))

const stateOptions = computed(() => [
  { value: 'all', label: t('nodes.page.filter.all'), count: forAxis.value.length },
  {
    value: 'online',
    label: t('nodes.page.filter.online'),
    count: forAxis.value.filter((n) => n.agentStatus === 'online').length,
  },
  {
    value: 'offline',
    label: t('nodes.page.filter.offline'),
    count: forAxis.value.filter((n) => n.agentStatus !== 'online').length,
  },
])

const roleOptions = computed(() =>
  facetOptions(
    nodes.value.filter((n) => matchesSearch(n) && matchesAgent(n)),
    (n) => n.role,
  ),
)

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

    <FilterBar
      :label="t('nodes.page.filterAriaLabel')"
      :shown="filtered.length"
      :total="nodes.length"
      :dirty="isFiltered"
      @clear="clearFilters"
    >
      <template #sort>
        <SortChip
          v-model="sort"
          :label="t('nodes.page.sort.ariaLabel')"
          :options="sortOptions"
        />
      </template>

      <SearchInput
        ref="searchRef"
        v-model="searchQuery"
        :placeholder="t('nodes.page.searchPlaceholder')"
        variant="filter"
        :max-width="240"
      />

      <QuickFilters
        v-model="agentFilter"
        :label="t('nodes.page.stateAxisAriaLabel')"
        :options="stateOptions"
      />

      <span
        class="fb-sep"
        aria-hidden="true"
      />

      <FacetChip
        v-model="roleFilter"
        :label="t('nodes.page.roleFacet')"
        :all-label="t('nodes.page.roleFacetAll')"
        :options="roleOptions"
      />
    </FilterBar>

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

    <!-- filtered to zero -->
    <EmptyState
      v-else-if="isFiltered"
      :heading="t('nodes.page.empty.noMatch.heading')"
      :cta-label="t('nodes.page.empty.noMatch.cta')"
      @cta="clearFilters"
    >
      <template #icon>
        <FilterX :size="20" />
      </template>
    </EmptyState>

    <!-- nothing reported at all: no Clear filters, there is nothing to clear -->
    <EmptyState
      v-else
      :heading="t('nodes.page.empty.none.heading')"
      :body="t('nodes.page.empty.none.body')"
    >
      <template #icon>
        <Server :size="20" />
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
