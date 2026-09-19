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
import { computed, ref, useTemplateRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { useQuery } from '@tanstack/vue-query'
import { Container as ContainerIcon, FilterX, Search } from '@lucide/vue'
import { containerKeys, listAllContainers } from '@/api/containers'
import { serviceKeys, listServices } from '@/api/services'
import { agentKeys, listAgents } from '@/api/agents'
import { nodeKeys, listNodes } from '@/api/nodes'
import ContainerCard from '@/components/ContainerCard.vue'
import type { CardWorkload } from '@/components/ContainerCard.vue'
import SkeletonCard from '@/components/SkeletonCard.vue'
import EmptyState from '@/components/EmptyState.vue'
import FilterSheet from '@/components/FilterSheet.vue'
import FilterBar from '@/components/FilterBar.vue'
import QuickFilters from '@/components/QuickFilters.vue'
import FacetChip from '@/components/FacetChip.vue'
import SortChip from '@/components/SortChip.vue'
import { facetOptions } from '@/lib/facets'
import { sortCards, type SortSpec } from '@/lib/sortCards'
import { containerStatus } from '@/lib/containerStatus'
import { useNodeNames } from '@/composables/useNodeNames'
import { composeWorkloadId } from '@/lib/workloadId'
import { useListRowFocus, SHORTCUT_ROW_ATTR } from '@/composables/useListRowFocus'
import { useShortcutContext } from '@/composables/useShortcutContext'
import { useResourceFilters } from '@/composables/useResourceFilters'

const { t } = useI18n()
const route = useRoute()
const { nameOf } = useNodeNames()

type Filter = 'all' | 'running' | 'not-running'

// The node facet is seeded from ?node=, which is what "View containers on this node" links to from
// Node Detail: the jump and the facet are the same filter, so arriving by link leaves the bar
// showing why the list is narrowed rather than silently hiding most of it.
const {
  searchQuery,
  facets: { status: activeFilter, node: nodeFilter },
  hasFilters: isFiltered,
  clearFilters,
} = useResourceFilters({
  facets: { status: 'all' as Filter, node: '' },
  initial: { node: typeof route.query.node === 'string' ? route.query.node : '' },
  trimSearch: true,
})

// The whole inventory, not a first page: every filter, facet count and sort below is taken over the
// rows the browser holds, and taken over one page they would describe that page, not the cluster.
const { data, isPending, isError } = useQuery({
  queryKey: containerKeys.inventory(),
  queryFn: ({ signal }) => listAllContainers(signal),
})

const { data: servicesData } = useQuery({
  queryKey: serviceKeys.list(),
  queryFn: ({ signal }) => listServices({ limit: 200 }, signal),
})

const { data: agentsData } = useQuery({
  queryKey: agentKeys.list(),
  queryFn: ({ signal }) => listAgents(signal),
})

useQuery({
  queryKey: nodeKeys.list(),
  queryFn: ({ signal }) => listNodes({}, signal),
})

// fallow-ignore-next-line complexity
const offlineNodeIds = computed<Set<string>>(() => {
  const ids = new Set<string>()
  for (const agent of agentsData.value ?? []) {
    if (agent.status === 'offline' && agent.nodeId) {
      ids.add(agent.nodeId)
    }
  }
  return ids
})

const serviceMap = computed<Map<string, string>>(() => {
  const m = new Map<string, string>()
  for (const svc of servicesData.value?.items ?? []) {
    m.set(svc.serviceId, svc.name)
  }
  return m
})

// fallow-ignore-next-line complexity
const serviceUpdateMap = computed<Map<string, string | undefined>>(() => {
  const m = new Map<string, string | undefined>()
  for (const svc of servicesData.value?.items ?? []) {
    m.set(svc.serviceId, svc.updateState ?? undefined)
  }
  return m
})

// fallow-ignore-next-line complexity
const serviceDecisionMap = computed<Map<string, string | undefined>>(() => {
  const m = new Map<string, string | undefined>()
  for (const svc of servicesData.value?.items ?? []) {
    m.set(svc.serviceId, svc.decision ?? undefined)
  }
  return m
})

// fallow-ignore-next-line complexity
const serviceReasonMap = computed<Map<string, string | undefined>>(() => {
  const m = new Map<string, string | undefined>()
  for (const svc of servicesData.value?.items ?? []) {
    m.set(svc.serviceId, svc.reason ?? undefined)
  }
  return m
})

const containers = computed(() => data.value?.items ?? [])

type Container = (typeof containers.value)[number]

// One predicate per control, so each facet's counts can be taken against the OTHER active filters
// rather than the unfiltered list — a menu should never offer a value that returns nothing.
// fallow-ignore-next-line complexity
function matchesSearch(c: Container): boolean {
  const q = searchQuery.value.trim().toLowerCase()
  if (!q) return true

  return (
    c.name.toLowerCase().includes(q) ||
    c.imageRef.toLowerCase().includes(q) ||
    (c.nodeId?.toLowerCase().includes(q) ?? false) ||
    (c.serviceId ? (serviceMap.value.get(c.serviceId) ?? '').toLowerCase().includes(q) : false)
  )
}

function matchesStatus(c: Container): boolean {
  if (activeFilter.value === 'running') return c.status === 'running'
  if (activeFilter.value === 'not-running') return c.status !== 'running'

  return true
}

function matchesNode(c: Container): boolean {
  return nodeFilter.value === '' || c.nodeId === nodeFilter.value
}

// Presentation order, kept outside useResourceFilters: a sort is not narrowing, so Clear filters
// leaves it alone (lib/sortCards.ts).
const sort = ref('attention')

function isStale(c: Container): boolean {
  return c.nodeId ? offlineNodeIds.value.has(c.nodeId) : false
}

// Attention tiers, bounded by what the payload carries and agreeing with the card: tier 0 is the
// card's failed badge (exited or dead — a finished job shares it, since task desired-state is not
// projected); tier 1 is the "look at this" middle — restarts, an unhealthy check, or the same stale
// marker the card shows for an offline node; tier 2 is still coming up.
// fallow-ignore-next-line complexity
function attentionTier(c: Container): number {
  const status = containerStatus(c)
  if (status === 'failed') return 0
  if ((c.restartCount ?? 0) > 0 || c.healthStatus === 'unhealthy' || isStale(c)) return 1
  if (status === 'pending' || status === 'starting' || status === 'restarting') return 2

  return 3
}

function createdAtMs(c: Container): number | null {
  const ms = c.createdAt ? Date.parse(c.createdAt) : NaN

  return Number.isNaN(ms) ? null : ms
}

const CONTAINER_SORTS: Record<string, SortSpec<Container>> = {
  attention: { tier: attentionTier },
  name: {},
  workload: { key: (c) => workloadFor(c)?.id ?? null },
  node: { key: (c) => (c.nodeId ? (nameOf.value(c.nodeId) ?? c.nodeId) : null) },
  restarts: { key: (c) => c.restartCount ?? 0, dir: -1 },
  newest: { key: createdAtMs, dir: -1 },
}

const sortOptions = computed(() => [
  { value: 'attention', label: t('containers.page.sort.attention') },
  { value: 'name', label: t('containers.page.sort.name') },
  { value: 'workload', label: t('containers.page.sort.workload') },
  { value: 'node', label: t('containers.page.sort.node') },
  { value: 'restarts', label: t('containers.page.sort.restarts') },
  { value: 'newest', label: t('containers.page.sort.newest') },
])

const filtered = computed(() =>
  sortCards(
    containers.value.filter((c) => matchesSearch(c) && matchesStatus(c) && matchesNode(c)),
    CONTAINER_SORTS[sort.value] ?? CONTAINER_SORTS.attention,
    (c) => c.name,
  ),
)

// No `open`: a card is a role="button" and owns Enter itself, so Enter on a focused card runs the
// card's own handler — including its rule about whether the destination is the owning Swarm workload
// or the container. Repeating that rule here would be a second answer that can disagree with it.
const { rowTabIndex } = useListRowFocus({
  rows: () => filtered.value.map((container) => container.containerId),
})

// `/` lands in this page's own filter rather than the command palette.
const searchRef = useTemplateRef<HTMLInputElement>('searchRef')
useShortcutContext().registerSearchInput(() => searchRef.value)

const forAxis = computed(() =>
  containers.value.filter((c) => matchesSearch(c) && matchesNode(c)),
)

const stateOptions = computed(() => [
  { value: 'all', label: t('containers.page.filter.all'), count: forAxis.value.length },
  {
    value: 'running',
    label: t('containers.page.filter.running'),
    count: forAxis.value.filter((c) => c.status === 'running').length,
  },
  {
    value: 'not-running',
    label: t('containers.page.filter.notRunning'),
    count: forAxis.value.filter((c) => c.status !== 'running').length,
  },
])

// Labelled with the name an operator gave the host, falling back to a short id — the raw node id
// is not something anyone recognises in a menu.
const nodeOptions = computed(() =>
  facetOptions(
    containers.value.filter((c) => matchesSearch(c) && matchesStatus(c)),
    (c) => c.nodeId,
    (id) => nameOf.value(id) ?? id.slice(0, 12),
  ),
)

// What the collapsed mobile trigger counts: the controls inside the sheet, not the search beside it.
const activeSheetFilters = computed(
  () => (activeFilter.value !== 'all' ? 1 : 0) + (nodeFilter.value !== '' ? 1 : 0),
)

// Strip Swarm-task suffix: "service.slot.taskid" → "service"
const TASK_NAME_RE = /^(.+)\.(\d+)\.([a-z0-9]+)$/

function baseWorkloadName(name: string): string {
  const m = TASK_NAME_RE.exec(name)
  return m ? m[1]! : name
}

// fallow-ignore-next-line complexity
function workloadFor(container: typeof containers.value[number]): CardWorkload | undefined {
  if (container.serviceId) {
    const name = serviceMap.value.get(container.serviceId) ?? container.serviceId
    const updateStatus = serviceUpdateMap.value.get(container.serviceId)
    const decision = serviceDecisionMap.value.get(container.serviceId)
    const reason = serviceReasonMap.value.get(container.serviceId)
    return { id: name, routeId: container.serviceId, type: 'swarm', updateStatus, decision, reason }
  }
  // Both labels or neither: com.docker.compose.project alone says a container was once associated
  // with a project, not that Compose owns it now — anything can set that label. Grouping a
  // project-label-only container under Compose would promise a service that has no entry to
  // reconcile it.
  if (container.composeProject && container.composeService) {
    // routeId is the encoded identity, not the display label: a Compose service is
    // (node, project, service), and "media/web" is neither addressable nor unambiguous — two nodes
    // can each run a project called media. Linking with the label produced a URL that went nowhere.
    return {
      id: `${container.composeProject}/${container.composeService}`,
      routeId: container.agentId
        ? composeWorkloadId(container.agentId, container.composeProject, container.composeService)
        : undefined,
      type: 'compose',
    }
  }
  return { id: baseWorkloadName(container.name), type: 'standalone' }
}
</script>

<template>
  <div class="containers">
    <header class="containers__header">
      <div>
        <h1 class="containers__title">
          {{ t('containers.page.heading') }}
        </h1>
        <p class="containers__sub">
          {{ t('containers.page.sub') }}
        </p>
      </div>
    </header>

    <FilterBar
      :label="t('containers.page.filterAriaLabel')"
      :shown="filtered.length"
      :total="containers.length"
      :dirty="isFiltered"
      @clear="clearFilters"
    >
      <template #sort>
        <SortChip
          v-model="sort"
          :label="t('containers.page.sort.ariaLabel')"
          :options="sortOptions"
        />
      </template>

      <div class="search-wrap">
        <Search
          class="search-wrap__icon"
          :size="15"
          :stroke-width="1.75"
          aria-hidden="true"
        />
        <input
          ref="searchRef"
          v-model="searchQuery"
          class="search-wrap__input"
          :placeholder="t('containers.page.searchPlaceholder')"
          :aria-label="t('containers.page.searchAriaLabel')"
          type="search"
        >
      </div>

      <!-- Inline on a wide viewport, behind one "Filters (n)" button on a phone. The search box
           beside it stays visible either way. -->
      <FilterSheet
        :label="t('containers.page.filtersSheetTitle')"
        :active-count="activeSheetFilters"
      >
        <QuickFilters
          v-model="activeFilter"
          :label="t('containers.page.stateAxisAriaLabel')"
          :options="stateOptions"
        />
        <span
          class="fb-sep"
          aria-hidden="true"
        />
        <FacetChip
          v-model="nodeFilter"
          :label="t('containers.page.nodeFacet')"
          :all-label="t('containers.page.nodeFacetAll')"
          :options="nodeOptions"
        />
      </FilterSheet>
    </FilterBar>

    <template v-if="isPending">
      <div class="containers__grid">
        <SkeletonCard
          v-for="i in 6"
          :key="i"
        />
      </div>
    </template>

    <div
      v-else-if="isError"
      class="containers__error"
    >
      {{ t('containers.page.error') }}
    </div>

    <template v-else-if="filtered.length">
      <div
        class="containers__grid"
        role="list"
        :aria-label="t('containers.page.listAriaLabel')"
      >
        <ContainerCard
          v-for="container in filtered"
          :key="container.containerId"
          :container="container"
          :stale="isStale(container)"
          :workload="workloadFor(container)"
          v-bind="{ [SHORTCUT_ROW_ATTR]: container.containerId }"
          :tabindex="rowTabIndex(container.containerId)"
        />
      </div>
    </template>

    <!-- filtered to zero -->
    <EmptyState
      v-else-if="isFiltered"
      :heading="t('containers.page.empty.noMatch.heading')"
      :cta-label="t('containers.page.empty.noMatch.cta')"
      @cta="clearFilters"
    >
      <template #icon>
        <FilterX :size="20" />
      </template>
    </EmptyState>

    <!-- nothing reported at all: no Clear filters, there is nothing to clear -->
    <EmptyState
      v-else
      :heading="t('containers.page.empty.none.heading')"
      :body="t('containers.page.empty.none.body')"
    >
      <template #icon>
        <ContainerIcon :size="20" />
      </template>
    </EmptyState>
  </div>
</template>

<style scoped>
.containers {
  display: flex;
  flex-direction: column;
}

.containers__header {
  display: flex;
  align-items: flex-end;
  gap: var(--space-4);
  margin-bottom: var(--space-5);
  line-height: normal;
}

.containers__title {
  font-size: var(--text-3xl);
  font-weight: var(--weight-semibold);
  color: var(--fg);
  margin: 0;
  letter-spacing: -0.01em;
}

.containers__sub {
  font-size: var(--text-sm);
  color: var(--fg-subtle);
  margin: 0;
}

.search-wrap {
  position: relative;
  flex: 1;
  max-width: 320px;
}

.search-wrap__icon {
  position: absolute;
  left: var(--space-2-5);
  top: 50%;
  transform: translateY(-50%);
  color: var(--fg-faint);
  pointer-events: none;
}

.search-wrap__input {
  width: 100%;
  height: 30px;
  padding: 0 var(--space-3) 0 32px;
  border: 1px solid var(--border-default);
  border-radius: var(--radius-md);
  background: var(--surface-2);
  color: var(--fg);
  font-family: var(--font-mono);
  font-size: var(--text-caption);
  outline: none;
}

.search-wrap__input::placeholder {
  font-family: var(--font-sans);
  color: var(--fg-faint);
}

.search-wrap__input:focus {
  border-color: var(--ring);
}

.containers__grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(340px, 100%), 1fr));
  gap: var(--space-3-5);
}

.containers__error {
  color: var(--danger);
  font-size: var(--text-sm);
}
</style>
