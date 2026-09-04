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
import {
  computed,
  onBeforeUnmount,
  ref,
  useTemplateRef,
  watch,
  type ComponentPublicInstance,
} from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { keepPreviousData, useInfiniteQuery } from '@tanstack/vue-query'
import { Boxes, FilterX } from '@lucide/vue'
import {
  listWorkloads,
  workloadKeys,
  type ListWorkloadsResponse,
  type Workload,
  type WorkloadChip,
} from '@/api/workloads'
import WorkloadCard from '@/components/WorkloadCard.vue'
import SkeletonCard from '@/components/SkeletonCard.vue'
import EmptyState from '@/components/EmptyState.vue'
import SearchInput from '@/components/SearchInput.vue'
import FilterChip from '@/components/FilterChip.vue'
import FilterSheet from '@/components/FilterSheet.vue'
import { useListRowFocus, SHORTCUT_ROW_ATTR } from '@/composables/useListRowFocus'
import { useShortcutContext } from '@/composables/useShortcutContext'

const { t } = useI18n()
const route = useRoute()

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

function routeChip(): WorkloadChip {
  const raw = route.query.filter
  const value = Array.isArray(raw) ? raw[0] : raw
  if (!value) return 'all'
  if (VALID_CHIPS.has(value as WorkloadChip)) return value as WorkloadChip

  return CHIP_ALIASES[value] ?? 'all'
}

type TypeFilter = '' | Workload['type']

// One page is a screenful of cards several times over; "Load more" fetches the next one. Pages are
// requested by offset rather than by a growing limit: the server clamps limit to 500, so a growing
// window would stop growing at 500 while still offering the button — the same silent truncation
// this page exists to remove, moved to a larger number.
const PAGE_SIZE = 60

const searchQuery = ref('')
const debouncedSearch = ref('')
const activeChip = ref<WorkloadChip>(routeChip())
const typeFilter = ref<TypeFilter>('')
const projectFilter = ref('')
const groupFilter = ref('')

// Server-side search means one request per keystroke without this.
let searchTimer: ReturnType<typeof setTimeout> | undefined

watch(searchQuery, (value) => {
  clearTimeout(searchTimer)
  searchTimer = setTimeout(() => {
    debouncedSearch.value = value.trim()
  }, 250)
})

onBeforeUnmount(() => clearTimeout(searchTimer))

// Every narrowing is part of the key, so changing one starts a fresh first page rather than keeping
// pages fetched under a filter that no longer applies.
const queryParams = computed(() => ({
  search: debouncedSearch.value || undefined,
  type: typeFilter.value || undefined,
  project: projectFilter.value || undefined,
  group: groupFilter.value || undefined,
  chip: activeChip.value,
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

// Grouping is over the loaded page, and says so in the heading counts: the server sorts by name, so
// a project's cards are not guaranteed to be contiguous across pages. Selecting the project itself
// is the way to see all of it, which is what the heading does.
type ProjectGroup = { project: string; items: Workload[] }

const grouped = computed<ProjectGroup[]>(() => {
  const byProject = new Map<string, Workload[]>()

  for (const workload of workloads.value) {
    const key = workload.project ?? ''
    const bucket = byProject.get(key)
    if (bucket) bucket.push(workload)
    else byProject.set(key, [workload])
  }

  const projectGroups = [...byProject.entries()]
    .filter(([project]) => project !== '')
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([project, items]) => ({ project, items }))

  const ungrouped = byProject.get('') ?? []

  // Ungrouped last: Swarm services and standalone containers have no project, and leading with them
  // would push the projects — the thing the grouping exists to show — below the fold.
  return ungrouped.length ? [...projectGroups, { project: '', items: ungrouped }] : projectGroups
})

// A single section is not a grouping; showing one heading over the whole list would be chrome that
// says nothing.
const showGroupHeadings = computed(() => grouped.value.length > 1)

// j/k walk the cards in the order they are rendered, groups included — the flat reading order, not
// the fetch order, so the keyboard follows the eye across project sections.
const rowIds = computed(() => grouped.value.flatMap((group) => group.items.map((item) => item.id)))

// No `open`: a card is a role="button" and owns Enter itself, so pressing it on a focused card runs
// the card's own handler and navigates. Registering a second opener here would be a second
// destination that could disagree with the one a click produces.
const { rowTabIndex } = useListRowFocus({ rows: rowIds })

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

const hasFilters = computed(
  () =>
    !!searchQuery.value.trim() ||
    activeChip.value !== 'all' ||
    typeFilter.value !== '' ||
    projectFilter.value !== '' ||
    groupFilter.value !== '',
)

function clearFilters() {
  searchQuery.value = ''
  debouncedSearch.value = ''
  activeChip.value = 'all'
  typeFilter.value = ''
  projectFilter.value = ''
  groupFilter.value = ''
}

function selectProject(project: string) {
  projectFilter.value = projectFilter.value === project ? '' : project
}

// Selecting the active group clears it, exactly as the project row behaves: the row is the only
// affordance for the filter, so it has to be able to undo itself.
function selectGroup(group: string) {
  groupFilter.value = groupFilter.value === group ? '' : group
}

function loadMore() {
  void fetchNextPage()
}
</script>

<template>
  <div class="workloads">
    <div class="page-head">
      <div>
        <h1>{{ t('workloads.page.heading') }}</h1>
        <p class="sub">
          {{ t('workloads.page.sub') }}
        </p>
      </div>
    </div>

    <div
      class="filterbar"
      role="group"
      :aria-label="t('workloads.page.filterAriaLabel')"
    >
      <SearchInput
        ref="searchRef"
        v-model="searchQuery"
        :placeholder="t('workloads.page.searchPlaceholder')"
        variant="filter"
        :max-width="240"
      />

      <!-- Every filter this page has, inline on a wide viewport and behind one "Filters (n)" button
           on a phone. It sits in the shared filter bar workloads.md describes, beside the search
           box — which stays outside it, because a filter can wait behind a button and the search
           box is how an operator finds one workload among hundreds. -->
      <FilterSheet
        :label="t('workloads.page.filtersSheetTitle')"
        :active-count="activeFilterCount"
      >
        <div class="filter-chips">
          <FilterChip
            :active="activeChip === 'all'"
            :count="counts.all"
            @click="activeChip = 'all'"
          >
            {{ t('workloads.page.filter.all') }}
          </FilterChip>
          <FilterChip
            :active="activeChip === 'needsAttention'"
            :count="counts.needsAttention"
            @click="activeChip = 'needsAttention'"
          >
            {{ t('workloads.page.filter.attention') }}
          </FilterChip>
          <FilterChip
            :active="activeChip === 'updatesAvailable'"
            :count="counts.updatesAvailable"
            @click="activeChip = 'updatesAvailable'"
          >
            {{ t('workloads.page.filter.updates') }}
          </FilterChip>
          <!-- Separate from Updates available on purpose: that chip offers an action Runhold can
             perform, this one reports a version only an IaC change can adopt. Both the count and
             the filtered page come from the server, so the tally and the list cannot disagree. -->
          <FilterChip
            :active="activeChip === 'newRelease'"
            :count="counts.releasesAvailable"
            @click="activeChip = 'newRelease'"
          >
            {{ t('workloads.page.filter.newRelease') }}
          </FilterChip>
        </div>

        <div
          class="filter-chips filter-chips--row"
          role="group"
          :aria-label="t('workloads.page.typeFilterAriaLabel')"
        >
          <FilterChip
            :active="typeFilter === ''"
            @click="typeFilter = ''"
          >
            {{ t('workloads.page.type.all') }}
          </FilterChip>
          <FilterChip
            :active="typeFilter === 'swarm'"
            @click="typeFilter = 'swarm'"
          >
            {{ t('workloads.page.type.swarm') }}
          </FilterChip>
          <FilterChip
            :active="typeFilter === 'compose'"
            @click="typeFilter = 'compose'"
          >
            {{ t('workloads.page.type.compose') }}
          </FilterChip>
          <FilterChip
            :active="typeFilter === 'standalone'"
            @click="typeFilter = 'standalone'"
          >
            {{ t('workloads.page.type.standalone') }}
          </FilterChip>
        </div>

        <div
          v-if="projects.length"
          class="filter-chips filter-chips--row"
          role="group"
          :aria-label="t('workloads.page.projectFilterAriaLabel')"
        >
          <span class="fb-label">{{ t('workloads.page.project.label') }}</span>
          <FilterChip
            :active="projectFilter === ''"
            @click="projectFilter = ''"
          >
            {{ t('workloads.page.project.all') }}
          </FilterChip>
          <FilterChip
            v-for="project in projects"
            :key="project"
            :active="projectFilter === project"
            @click="selectProject(project)"
          >
            {{ project }}
          </FilterChip>
        </div>

        <div
          v-if="groups.length"
          class="filter-chips filter-chips--row"
          role="group"
          :aria-label="t('workloads.page.groupFilterAriaLabel')"
        >
          <span class="fb-label">{{ t('workloads.page.group.label') }}</span>
          <FilterChip
            :active="groupFilter === ''"
            @click="groupFilter = ''"
          >
            {{ t('workloads.page.group.all') }}
          </FilterChip>
          <FilterChip
            v-for="group in groups"
            :key="group"
            :active="groupFilter === group"
            @click="selectGroup(group)"
          >
            {{ group }}
          </FilterChip>
        </div>
      </FilterSheet>

      <span class="fb-count">
        {{ workloads.length }} {{ t('common.of') }} {{ total }}
      </span>
    </div>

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
      <section
        v-for="group in grouped"
        :key="group.project || 'ungrouped'"
        class="group"
      >
        <h2
          v-if="showGroupHeadings"
          class="group__head"
        >
          <button
            v-if="group.project"
            type="button"
            class="group__filter"
            :aria-pressed="projectFilter === group.project"
            @click="selectProject(group.project)"
          >
            {{ group.project }}
          </button>
          <span v-else>{{ t('workloads.page.project.ungrouped') }}</span>
          <span class="group__count">{{ group.items.length }}</span>
        </h2>

        <div
          class="cardgrid"
          role="list"
          :aria-label="group.project || t('workloads.page.listAriaLabel')"
        >
          <WorkloadCard
            v-for="workload in group.items"
            :key="workload.id"
            :workload="workload"
            v-bind="{ [SHORTCUT_ROW_ATTR]: workload.id }"
            :tabindex="rowTabIndex(workload.id)"
          />
        </div>
      </section>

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
  flex-wrap: wrap;
}

/* Type and Project stay rows of their own on a wide viewport (workloads.md), while living in the
   same bar the sheet collapses on a phone: a full-width basis forces the line break, and the order
   keeps the "n of m" tally on the search line where the bar diagram in that doc puts it. Inside the
   sheet the body is a column, so neither applies. */
@media (min-width: 769px) {
  .filter-chips--row {
    flex-basis: 100%;
    order: 1;
    margin-bottom: var(--space-1);
  }
}

.fb-count {
  font-size: var(--text-caption);
  color: var(--fg-faint);
  margin-left: auto;
}

.fb-label {
  font-size: var(--text-caption);
  color: var(--fg-faint);
}

.group {
  display: flex;
  flex-direction: column;
  gap: var(--space-2-5);
  margin-bottom: var(--space-5);
}

.group__head {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
  color: var(--fg-muted);
  margin: 0;
}

.group__filter {
  background: none;
  border: none;
  padding: 0;
  font: inherit;
  color: inherit;
  cursor: pointer;
}

.group__filter:hover {
  color: var(--fg);
}

.group__filter:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: 2px;
  border-radius: var(--radius-sm);
}

.group__count {
  font-size: var(--text-caption);
  color: var(--fg-faint);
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
  gap: var(--space-3-5);
}

.workloads__error {
  color: var(--danger);
  font-size: var(--text-sm);
}
</style>
