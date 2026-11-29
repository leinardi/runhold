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
import { computed, useTemplateRef, type ComponentPublicInstance } from 'vue'
import { useI18n } from 'vue-i18n'
import { keepPreviousData, useInfiniteQuery } from '@tanstack/vue-query'
import { Boxes, FilterX } from '@lucide/vue'
import {
  listWorkloads,
  workloadKeys,
  type ListWorkloadsResponse,
  type Workload,
  type WorkloadChip,
  type WorkloadSort,
} from '@/api/workloads'
import WorkloadCard from '@/components/WorkloadCard.vue'
import SkeletonCard from '@/components/SkeletonCard.vue'
import EmptyState from '@/components/EmptyState.vue'
import SearchInput from '@/components/SearchInput.vue'
import FilterBar from '@/components/FilterBar.vue'
import QuickFilters from '@/components/QuickFilters.vue'
import FacetChip from '@/components/FacetChip.vue'
import SortChip from '@/components/SortChip.vue'
import FilterSheet from '@/components/FilterSheet.vue'
import PageHead from '@/components/PageHead.vue'
import { useListRowFocus, SHORTCUT_ROW_ATTR } from '@/composables/useListRowFocus'
import { useWorkloadRowActions } from '@/composables/useRowShortcuts'
import { useShortcutContext } from '@/composables/useShortcutContext'
import { useResourceFilters } from '@/composables/useResourceFilters'
import { useDebouncedSearch } from '@/composables/useDebouncedSearch'
import { oneOf, useQueryParam } from '@/composables/useQueryParam'
import { countedOptions } from '@/lib/facets'
import { keepFocusAfter } from '@/composables/useFocusReturn'

const { t } = useI18n()

// The chip vocabulary is the server's. The page used to compute these itself over the first 200
// services it happened to fetch, which made every tally a statement about a page rather than about
// the cluster.
const VALID_CHIPS = new Set<WorkloadChip>(['all', 'needsAttention', 'updatesAvailable', 'newRelease'])

// The page shipped with filter=attention/updates in its query vocabulary, so any bookmark carrying
// the old spelling still lands on the filter it names instead of a silently unfiltered list.
const CHIP_ALIASES: Record<string, WorkloadChip> = {
  attention: 'needsAttention',
  updates: 'updatesAvailable',
}

function parseChip(raw: string): WorkloadChip | undefined {
  return VALID_CHIPS.has(raw as WorkloadChip) ? raw as WorkloadChip : CHIP_ALIASES[raw]
}

type TypeFilter = '' | Workload['type']

// One page is a screenful of cards several times over; "Load more" fetches the next one. Pages are
// requested by offset rather than by a growing limit: the server clamps limit to 500, so a growing
// window would stop growing at 500 while still offering the button — the same silent truncation
// this page exists to remove, moved to a larger number.
const PAGE_SIZE = 60

const {
  searchQuery,
  facets: { chip: activeChip, type: typeFilter, project: projectFilter, group: groupFilter },
  hasFilters,
  clearFilters,
} = useResourceFilters({
  facets: { chip: 'all' as WorkloadChip, type: '' as TypeFilter, project: '', group: '' },
  queryKeys: { chip: 'filter' },
  parsers: { chip: parseChip, type: oneOf(['swarm', 'compose', 'standalone']) },
  trimSearch: true,
})

// Presentation order, kept outside useResourceFilters: a sort is not narrowing, so Clear filters
// leaves it alone. Server-side, because the list is paginated — ordering one page would describe
// that page, not the cluster.
const sort = useQueryParam('sort', 'attention', {
  parse: oneOf(['attention', 'name', 'project', 'lastAction']),
})

const sortOptions = computed(() => [
  { value: 'attention', label: t('workloads.page.sort.attention') },
  { value: 'name', label: t('workloads.page.sort.name') },
  { value: 'project', label: t('workloads.page.sort.project') },
  { value: 'lastAction', label: t('workloads.page.sort.lastAction') },
])

// Server-side search: one request per word typed, not per keystroke.
const debouncedSearch = useDebouncedSearch(searchQuery)

// Every narrowing is part of the key, so changing one starts a fresh first page rather than keeping
// pages fetched under a filter that no longer applies.
const queryParams = computed(() => ({
  search: debouncedSearch.value || undefined,
  type: typeFilter.value || undefined,
  project: projectFilter.value || undefined,
  group: groupFilter.value || undefined,
  chip: activeChip.value,
  sort: sort.value as WorkloadSort,
  limit: PAGE_SIZE,
}))

const { data, isPending, isError, fetchNextPage, hasNextPage, isFetchingNextPage } = useInfiniteQuery({
  queryKey: computed(() => workloadKeys.list(queryParams.value)),
  queryFn: ({ pageParam, signal }) =>
    listWorkloads({ ...queryParams.value, offset: pageParam as number }, signal),
  initialPageParam: 0,
  getNextPageParam: (lastPage: ListWorkloadsResponse, pages: ListWorkloadsResponse[]) => {
    const loaded = pages.reduce((count, page) => count + page.items.length, 0)

    // A page that came back empty ends the list even if total disagrees: the projection is
    // recomputed per request, so a shrinking inventory must not leave the button asking forever.
    if (lastPage.items.length === 0 || loaded >= lastPage.total) return undefined

    return loaded
  },
  // Filtering is a narrowing of what is already on screen; replacing the list with skeletons on
  // every chip click would make the page flicker through a loading state it does not need.
  placeholderData: keepPreviousData,
})

// The totals and the project list describe the whole matching set, so the newest page's copy is the
// current answer — an earlier page's is a snapshot of an older request.
const latestPage = computed(() => data.value?.pages.at(-1))

const workloads = computed(() => data.value?.pages.flatMap((page) => page.items) ?? [])
const total = computed(() => latestPage.value?.total ?? 0)
const counts = computed(
  () => latestPage.value?.counts ?? {
    all: 0,
    needsAttention: 0,
    updatesAvailable: 0,
    releasesAvailable: 0,
  },
)
const projects = computed(() => latestPage.value?.projects ?? [])
// The whole inventory's runhold.group values, for the same reason projects is: a row built from the
// loaded page could not offer the group whose only workload is on a later page.
const groups = computed(() => latestPage.value?.groups ?? [])

const hasMore = computed(() => hasNextPage.value)

// j/k walk the cards in the order they are rendered, which is the server's order.
const rowIds = computed(() => workloads.value.map((item) => item.id))

// No `open`: a card is a role="button" and owns Enter itself; a second opener here could disagree
// with the one a click produces. The focused card's letters are the detail page's (L/T/I/R/X).
const { rowTabIndex } = useListRowFocus({ rows: rowIds, actions: useWorkloadRowActions(() => workloads.value) })

// `/` lands in this page's own filter rather than the command palette.
const searchRef = useTemplateRef<ComponentPublicInstance>('searchRef')
useShortcutContext().registerSearchInput(
  () => searchRef.value?.$el?.querySelector('input') ?? null,
)

// What the collapsed "Filters (n)" button counts: the narrowings in the sheet, not the search box
// beside it, which stays visible and says what it is.
const activeFilterCount = computed(() =>
  (activeChip.value !== 'all' ? 1 : 0)
  + (typeFilter.value !== '' ? 1 : 0)
  + (projectFilter.value !== '' ? 1 : 0)
  + (groupFilter.value !== '' ? 1 : 0),
)

// The axis carries the server's own counts, which describe the whole matching set rather than the
// loaded page — the one place on this bar a count can be honest.
const chipOptions = computed(() => [
  { value: 'all', label: t('workloads.page.filter.all'), count: counts.value.all },
  {
    value: 'needsAttention',
    label: t('workloads.page.filter.attention'),
    count: counts.value.needsAttention,
  },
  {
    value: 'updatesAvailable',
    label: t('workloads.page.filter.updates'),
    count: counts.value.updatesAvailable,
  },
  // Separate from Updates available on purpose: that one offers an action Runhold can perform,
  // this one reports a version only an IaC change can adopt.
  {
    value: 'newRelease',
    label: t('workloads.page.filter.newRelease'),
    count: counts.value.releasesAvailable,
  },
])

// Facet counts come from the server, taken over the whole matching set with every other filter
// applied but the facet's own — the loaded page is only one page, so counting it would describe the
// page while appearing to describe the cluster. A value no workload would match is left out, as the
// console's menus do. Types keep their fixed order; projects and groups are sorted by the server.
const facetCounts = computed(() => latestPage.value?.facets)

const TYPE_ORDER = ['swarm', 'compose', 'standalone']

const typeLabels = computed<Record<string, string>>(() => ({
  swarm: t('workloads.page.type.swarm'),
  compose: t('workloads.page.type.compose'),
  standalone: t('workloads.page.type.standalone'),
}))

const typeOptions = computed(() =>
  countedOptions(
    facetCounts.value?.types,
    typeFilter.value,
    (value) => typeLabels.value[value] ?? value,
  ).sort((a, b) => TYPE_ORDER.indexOf(a.value) - TYPE_ORDER.indexOf(b.value)),
)

const projectOptions = computed(() =>
  countedOptions(facetCounts.value?.projects, projectFilter.value),
)

const groupOptions = computed(() => countedOptions(facetCounts.value?.groups, groupFilter.value))

// Focus goes with the button, disabled while a page loads and gone after the last: it comes back to
// the button while there is more, else to the last card loaded (QA-180).
function loadMore() {
  void keepFocusAfter(fetchNextPage(), () => document.querySelector('.loadmore__btn'), () => document.querySelector('.cardgrid')?.lastElementChild)
}
</script>

<template>
  <div class="workloads">
    <PageHead
      :heading="t('workloads.page.heading')"
      :sub="t('workloads.page.sub')"
    />

    <FilterBar
      :label="t('workloads.page.filterAriaLabel')"
      :shown="workloads.length"
      :total="total"
      :dirty="hasFilters"
      @clear="clearFilters"
    >
      <template #sort>
        <SortChip
          v-model="sort"
          :label="t('workloads.page.sort.ariaLabel')"
          :options="sortOptions"
        />
      </template>

      <SearchInput
        ref="searchRef"
        v-model="searchQuery"
        :placeholder="t('workloads.page.searchPlaceholder')"
        variant="filter"
      />

      <!-- Every filter this page has, inline on a wide viewport and behind one "Filters (n)" button
           on a phone. It sits in the shared filter bar workloads.md describes, beside the search
           box — which stays outside it, because a filter can wait behind a button and the search
           box is how an operator finds one workload among hundreds. -->
      <FilterSheet
        :label="t('workloads.page.filtersSheetTitle')"
        :active-count="activeFilterCount"
      >
        <QuickFilters
          v-model="activeChip"
          :label="t('workloads.page.stateAxisAriaLabel')"
          :options="chipOptions"
        />

        <span
          class="fb-sep"
          aria-hidden="true"
        />

        <FacetChip
          v-model="typeFilter"
          :label="t('workloads.page.typeFacet')"
          :all-label="t('workloads.page.type.all')"
          :options="typeOptions"
        />
        <FacetChip
          v-if="projects.length || projectFilter"
          v-model="projectFilter"
          :label="t('workloads.page.projectFacet')"
          :all-label="t('workloads.page.project.all')"
          :options="projectOptions"
        />
        <!-- Absent when nothing declares a group: an empty picker filters nothing. A value set from a
             URL keeps its chip, so the narrowing it applies is never invisible. -->
        <FacetChip
          v-if="groups.length || groupFilter"
          v-model="groupFilter"
          :label="t('workloads.page.groupFacet')"
          :all-label="t('workloads.page.group.all')"
          :options="groupOptions"
        />
      </FilterSheet>
    </FilterBar>

    <template v-if="isPending">
      <div class="cardgrid">
        <SkeletonCard
          v-for="i in 6"
          :key="i"
        />
      </div>
    </template>

    <div
      v-else-if="isError"
      class="workloads__error"
    >
      {{ t('workloads.page.error') }}
    </div>

    <template v-else-if="workloads.length">
      <div
        class="cardgrid"
        role="list"
        :aria-label="t('workloads.page.listAriaLabel')"
      >
        <WorkloadCard
          v-for="workload in workloads"
          :key="workload.id"
          :workload="workload"
          v-bind="{ [SHORTCUT_ROW_ATTR]: workload.id }"
          :tabindex="rowTabIndex(workload.id)"
        />
      </div>

      <div
        v-if="hasMore"
        class="loadmore"
      >
        <button
          type="button"
          class="loadmore__btn"
          :disabled="isFetchingNextPage"
          @click="loadMore"
        >
          {{ t('workloads.page.loadMore') }}
        </button>
      </div>
    </template>

    <!-- filtered to zero -->
    <EmptyState
      v-else-if="hasFilters"
      :heading="t('workloads.page.empty.noMatch.heading')"
      :cta-label="t('workloads.page.empty.noMatch.cta')"
      @cta="clearFilters"
    >
      <template #icon>
        <FilterX :size="20" />
      </template>
    </EmptyState>

    <!-- no workloads at all -->
    <EmptyState
      v-else
      :heading="t('workloads.page.empty.none.heading')"
      :body="t('workloads.page.empty.none.body')"
    >
      <template #icon>
        <Boxes :size="20" />
      </template>
    </EmptyState>
  </div>
</template>

<style scoped>
.workloads {
  display: flex;
  flex-direction: column;
}

.loadmore {
  display: flex;
  justify-content: center;
  margin-bottom: var(--space-5);
}

.loadmore__btn {
  height: 30px;
  padding: 0 var(--space-4);
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
  border-radius: var(--radius-full);
  border: 1px solid var(--border-default);
  background: var(--surface-2);
  color: var(--fg-muted);
  cursor: pointer;
}

.loadmore__btn:hover {
  color: var(--fg);
  border-color: var(--border-strong);
}

.loadmore__btn:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: 2px;
}

.cardgrid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(340px, 100%), 1fr));
  gap: calc(var(--density-cell-padding-y) + var(--space-0-5));
}

.workloads__error {
  color: var(--danger);
  font-size: var(--text-sm);
}
</style>
