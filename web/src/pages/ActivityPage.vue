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
import { ref, computed, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useInfiniteQuery } from '@tanstack/vue-query'
import { Download, FilterX, History } from '@lucide/vue'
import { auditKeys, listAuditEvents } from '@/api/audit'
import type { ListAuditParams, ListAuditResponse } from '@/api/audit'
import ActivityListHeader from '@/components/ActivityListHeader.vue'
import ActivityRow from '@/components/ActivityRow.vue'
import SearchInput from '@/components/SearchInput.vue'
import FilterBar from '@/components/FilterBar.vue'
import FacetChip from '@/components/FacetChip.vue'
import SortChip from '@/components/SortChip.vue'
import FilterChip from '@/components/FilterChip.vue'
import FilterSheet from '@/components/FilterSheet.vue'
import { useNodeNames } from '@/composables/useNodeNames'
import { useAuditDetailText } from '@/composables/useAuditOutcomePhrase'
import { useAuditResultLabel } from '@/composables/useAuditResultLabel'
import { useResourceFilters } from '@/composables/useResourceFilters'
import { countedOptions } from '@/lib/facets'
import EmptyState from '@/components/EmptyState.vue'
import SkeletonCard from '@/components/SkeletonCard.vue'
import Pager from '@/components/Pager.vue'
import BlockedBtn from '@/components/BlockedBtn.vue'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const { namedNodes } = useNodeNames()
const auditResultLabel = useAuditResultLabel()
const detailText = useAuditDetailText()

const PAGE_SIZE = 100

const RANGE_MINUTES: Record<string, number> = { '1h': 60, '24h': 24 * 60, '7d': 7 * 24 * 60 }

function routeParam(key: string): string {
  const raw = route.query[key]
  return typeof raw === 'string' ? raw : ''
}

// Time direction. Presentation order rather than narrowing, so it is kept outside
// useResourceFilters and Clear filters leaves it alone; it is part of the query key, so changing it
// starts again from the first page.
const order = ref<string>('newest')

const orderOptions = computed(() => [
  { value: 'newest', label: t('activity.page.order.newest') },
  { value: 'oldest', label: t('activity.page.order.oldest') },
])

// Every facet narrows server-side. The log is unbounded and paginated, so a filter applied to the
// loaded page would describe the page rather than the log — an operator looking for last week's
// failure would be told there is none. The search box is seeded from ?q= once, on arrival.
const {
  searchQuery,
  facets: {
    targetType: targetTypeFilter,
    node: nodeFilter,
    action: actionFilter,
    result: resultFilter,
    trigger: triggerFilter,
    range: rangeFilter,
  },
  hasFilters: isFiltered,
  clearFilters,
} = useResourceFilters({
  facets: { targetType: '', node: '', action: '', result: '', trigger: '', range: '' },
  searchRouteKey: 'q',
  trimSearch: true,
  extraActive: () => runIdFilter.value !== '',
  onClear: clearRunIdFilter,
})

// The cutoff is captured when the range is chosen, not recomputed on every render: a `since` that
// slides with the clock would change the query key continuously and refetch the list forever.
const sinceIso = ref('')

watch(rangeFilter, (range) => {
  const minutes = RANGE_MINUTES[range]
  sinceIso.value = minutes === undefined ? '' : new Date(Date.now() - minutes * 60_000).toISOString()
})

// ?runId= is a first-class filter (deep-linked from a run's "View in activity" jump), applied
// server-side rather than folded into the free-text search — see maintenance.md §10.7. Derived
// straight from the route (not a seeded ref) so navigating between two ?runId= links re-scopes
// the query instead of getting stuck on the first one.
const runIdFilter = computed(() => routeParam('runId'))

const queryParams = computed<ListAuditParams>(() => ({
  limit: PAGE_SIZE,
  order: order.value === 'oldest' ? 'asc' : 'desc',
  facets: true,
  runId: runIdFilter.value || undefined,
  targetType: targetTypeFilter.value || undefined,
  nodeId: nodeFilter.value || undefined,
  action: actionFilter.value || undefined,
  result: (resultFilter.value || undefined) as ListAuditParams['result'],
  trigger: triggerFilter.value || undefined,
  since: sinceIso.value || undefined,
}))

// Pages of PAGE_SIZE by offset. A growing limit would stop growing at the 500 the server clamps it
// to while still offering the button, silently truncating the log. Every facet and the order are in
// the key, so changing one starts a fresh first page instead of appending to pages fetched under a
// different query.
const { data, isPending, isFetchingNextPage, hasNextPage, fetchNextPage } = useInfiniteQuery({
  queryKey: computed(() => auditKeys.list(queryParams.value)),
  queryFn: ({ pageParam, signal }) =>
    listAuditEvents({ ...queryParams.value, offset: pageParam as number }, signal),
  initialPageParam: 0,
  getNextPageParam: (lastPage: ListAuditResponse, _pages: ListAuditResponse[], lastOffset: number) => {
    const next = lastOffset + PAGE_SIZE

    return next < lastPage.meta.total ? next : undefined
  },
})

const pages = computed(() => data.value?.pages ?? [])
const events = computed(() => pages.value.flatMap((page) => page.events))
// The newest page's copy of the counts: they describe the whole matching log, and the latest
// response is the most current answer. Either way it is the number the pager walks through.
const latestPage = computed(() => pages.value.at(-1))
const matchingTotal = computed(() => latestPage.value?.meta.total ?? 0)
const hasMore = computed(() => hasNextPage.value)

function loadMore() {
  void fetchNextPage()
}

function clearRunIdFilter() {
  const { runId: _drop, ...rest } = route.query
  void router.replace({ query: rest })
}

// fallow-ignore-next-line complexity
const filtered = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  if (!q) return events.value
  return events.value.filter(
    // fallow-ignore-next-line complexity
    (e) =>
      e.actor.toLowerCase().includes(q) ||
      e.action.toLowerCase().includes(q) ||
      (e.targetName ?? '').toLowerCase().includes(q) ||
      e.targetType.toLowerCase().includes(q) ||
      e.operationId.toLowerCase().includes(q) ||
      (e.runId ?? '').toLowerCase().includes(q) ||
      // The detail column as it is rendered, not as it is stored: an operator searching for
      // "rolling restart", "reclaimed" or the error a failed action reported is searching for what
      // they can see, and the stored form is enums and byte counts. Same function the column uses,
      // so the two cannot drift apart.
      detailText(e).toLowerCase().includes(q),
  )
})

// Facet option lists, counted by the server over the whole matching log (each facet ignoring only
// its own filter), because the only rows the browser holds are the loaded page and a number taken
// from those would describe the page while appearing to describe the log. A value with no matching
// events is left out, as the console's menus do. The free-text search is client-side over the loaded
// page, so these counts do not reflect it.
const facetCounts = computed(() => latestPage.value?.facets)

// Labels for the closed vocabularies the API defines. Every key spelled out rather than
// interpolated, so the i18n linter can see which ones are used — the same rule useAuditResultLabel
// follows.
const targetTypeLabels = computed<Record<string, string>>(() => ({
  service: t('activity.targetType.service'),
  compose_service: t('activity.targetType.compose_service'),
  container: t('activity.targetType.container'),
  node: t('activity.targetType.node'),
  agent: t('activity.targetType.agent'),
  agent_token: t('activity.targetType.agent_token'),
  job: t('activity.targetType.job'),
  network: t('activity.targetType.network'),
  volume: t('activity.targetType.volume'),
  config: t('activity.targetType.config'),
  secret: t('activity.targetType.secret'),
}))

const triggerLabels = computed<Record<string, string>>(() => ({
  manual: t('activity.trigger.manual'),
  schedule: t('activity.trigger.schedule'),
  api_token: t('activity.trigger.api_token'),
}))

const nodeLabels = computed(() => new Map(namedNodes.value.map((node) => [node.id, node.label])))

const targetTypeOptions = computed(() =>
  countedOptions(
    facetCounts.value?.targetTypes,
    targetTypeFilter.value,
    (value) => targetTypeLabels.value[value] ?? value,
  ),
)

const nodeOptions = computed(() =>
  countedOptions(
    facetCounts.value?.nodes,
    nodeFilter.value,
    (value) => nodeLabels.value.get(value) ?? value,
  ),
)

// Action names are minted by whatever emitted the event, so there is no vocabulary to translate.
const actionOptions = computed(() =>
  countedOptions(facetCounts.value?.actions, actionFilter.value, (value) =>
    value.replace(/[._]/g, ' '),
  ),
)

const resultOptions = computed(() =>
  // Labels from the shared translator, so a result reads the same here as it does on a row.
  countedOptions(facetCounts.value?.results, resultFilter.value, auditResultLabel),
)

const triggerOptions = computed(() =>
  countedOptions(
    facetCounts.value?.triggers,
    triggerFilter.value,
    (value) => triggerLabels.value[value] ?? value,
  ),
)

// Keys match RANGE_MINUTES, which turns the chosen one into the `since` the server filters on.
const rangeOptions = computed(() => [
  { value: '1h', label: t('activity.range.1h') },
  { value: '24h', label: t('activity.range.24h') },
  { value: '7d', label: t('activity.range.7d') },
])

const facetFilters = computed(() => [
  targetTypeFilter.value,
  nodeFilter.value,
  actionFilter.value,
  resultFilter.value,
  triggerFilter.value,
  rangeFilter.value,
])

// What the collapsed mobile trigger counts: the controls inside the sheet, plus the run chip when
// an operator arrived from a run report. Search is not counted — it stays visible beside it.
const activeSheetFilters = computed(
  () => facetFilters.value.filter((value) => value !== '').length + (runIdFilter.value ? 1 : 0),
)

</script>

<template>
  <div class="activity">
    <div class="page-head">
      <div>
        <h1>{{ t('activity.page.heading') }}</h1>
        <p class="sub">
          {{ t('activity.page.sub') }}
        </p>
      </div>
      <div class="actions">
        <BlockedBtn :reason="t('activity.page.exportBlocked')">
          <button
            class="act-btn secondary"
            aria-disabled="true"
          >
            <Download :size="15" />
            {{ t('activity.page.export') }}
          </button>
        </BlockedBtn>
      </div>
    </div>

    <FilterBar
      :label="t('activity.page.filterAriaLabel')"
      :shown="filtered.length"
      :total="matchingTotal"
      :unit="t('activity.page.tallyUnit')"
      :dirty="isFiltered"
      @clear="clearFilters"
    >
      <template #sort>
        <SortChip
          v-model="order"
          :label="t('activity.page.order.ariaLabel')"
          :options="orderOptions"
        />
      </template>

      <SearchInput
        v-model="searchQuery"
        :placeholder="t('activity.page.searchPlaceholder')"
        :max-width="260"
      />
      <span
        class="fb-sep"
        aria-hidden="true"
      />
      <!-- On a phone every facet collapses behind "Filters (n)", so the count means the same thing
           here as it does on Workloads. -->
      <FilterSheet
        :label="t('activity.page.filtersSheetTitle')"
        :active-count="activeSheetFilters"
      >
        <FacetChip
          v-model="targetTypeFilter"
          :label="t('activity.page.facet.resource.label')"
          :all-label="t('activity.page.facet.resource.all')"
          :options="targetTypeOptions"
        />
        <FacetChip
          v-model="nodeFilter"
          :label="t('activity.page.facet.node.label')"
          :all-label="t('activity.page.facet.node.all')"
          :options="nodeOptions"
        />
        <FacetChip
          v-model="actionFilter"
          :label="t('activity.page.facet.action.label')"
          :all-label="t('activity.page.facet.action.all')"
          :options="actionOptions"
        />
        <FacetChip
          v-model="resultFilter"
          :label="t('activity.page.facet.result.label')"
          :all-label="t('activity.page.facet.result.all')"
          :options="resultOptions"
        />
        <FacetChip
          v-model="triggerFilter"
          :label="t('activity.page.facet.trigger.label')"
          :all-label="t('activity.page.facet.trigger.all')"
          :options="triggerOptions"
        />
        <FacetChip
          v-model="rangeFilter"
          :label="t('activity.page.facet.range.label')"
          :all-label="t('activity.page.facet.range.all')"
          :options="rangeOptions"
        />
        <!-- Not a facet: the run filter exists only when an operator arrived from a maintenance
             run, and it is a toggle that undoes itself rather than one value out of many. -->
        <FilterChip
          v-if="runIdFilter"
          active
          :title="t('activity.page.runIdFilterClear')"
          @click="clearRunIdFilter"
        >
          {{ t('activity.page.runIdFilter', { id: runIdFilter.slice(0, 8) }) }}
        </FilterChip>
      </FilterSheet>
    </FilterBar>

    <div
      class="card"
      style="overflow: hidden"
    >
      <template v-if="isPending">
        <SkeletonCard :rows="8" />
      </template>
      <template v-else-if="filtered.length">
        <ActivityListHeader />
        <ActivityRow
          v-for="event in filtered"
          :key="event.operationId"
          :event="event"
        />
        <Pager
          mode="stream"
          :loading="isFetchingNextPage"
          :has-more="hasMore"
          :direction="order === 'oldest' ? 'newer' : 'older'"
          @load-more="loadMore"
        />
      </template>
      <!-- filtered to zero -->
      <EmptyState
        v-else-if="isFiltered"
        variant="plain"
        :heading="t('activity.page.empty.noMatch.heading')"
        :cta-label="t('activity.page.empty.noMatch.cta')"
        @cta="clearFilters"
      >
        <template #icon>
          <FilterX :size="20" />
        </template>
      </EmptyState>

      <!-- nothing recorded at all: no Clear filters, there is nothing to clear -->
      <EmptyState
        v-else
        variant="plain"
        :heading="t('activity.page.empty.none.heading')"
        :body="t('activity.page.empty.none.body')"
      >
        <template #icon>
          <History :size="20" />
        </template>
      </EmptyState>
    </div>
  </div>
</template>

<style scoped>
.activity {
  display: flex;
  flex-direction: column;
}

.page-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: var(--space-4);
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

.actions {
  flex: none;
}

.act-btn {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  height: 30px;
  padding: 0 var(--space-3);
  border-radius: var(--radius-md);
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
  cursor: pointer;
  border: 1px solid var(--border-default);
}

.act-btn.secondary {
  background: transparent;
  color: var(--fg-muted);
}

.act-btn.secondary:hover:not(:disabled) {
  background: var(--surface-3);
  color: var(--fg);
}

.act-btn:disabled {
  opacity: 0.4;
  cursor: not-allowed;
}

.card {
  background: var(--surface-2);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
}
</style>
