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
import { useQuery } from '@tanstack/vue-query'
import { Download, History } from '@lucide/vue'
import { auditKeys, listAuditEvents } from '@/api/audit'
import type { ListAuditParams } from '@/api/audit'
import ActivityListHeader from '@/components/ActivityListHeader.vue'
import ActivityRow from '@/components/ActivityRow.vue'
import SearchInput from '@/components/SearchInput.vue'
import FilterBar from '@/components/FilterBar.vue'
import FacetChip from '@/components/FacetChip.vue'
import FilterChip from '@/components/FilterChip.vue'
import FilterSheet from '@/components/FilterSheet.vue'
import { useNodeNames } from '@/composables/useNodeNames'
import { useAuditResultLabel } from '@/composables/useAuditResultLabel'
import { useResourceFilters } from '@/composables/useResourceFilters'
import EmptyState from '@/components/EmptyState.vue'
import SkeletonCard from '@/components/SkeletonCard.vue'
import Pager from '@/components/Pager.vue'
import BlockedBtn from '@/components/BlockedBtn.vue'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const { namedNodes } = useNodeNames()
const auditResultLabel = useAuditResultLabel()

const PAGE_SIZE = 100

// The four results the API defines. Their labels come from the shared translator, so a result
// reads the same here as it does on a row.
const RESULTS = ['success', 'failure', 'partial', 'indeterminate'] as const

const RANGE_MINUTES: Record<string, number> = { '1h': 60, '24h': 24 * 60, '7d': 7 * 24 * 60 }

function routeParam(key: string): string {
  const raw = route.query[key]
  return typeof raw === 'string' ? raw : ''
}

const limit = ref(PAGE_SIZE)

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
  limit: limit.value,
  runId: runIdFilter.value || undefined,
  targetType: targetTypeFilter.value || undefined,
  nodeId: nodeFilter.value || undefined,
  action: actionFilter.value || undefined,
  result: (resultFilter.value || undefined) as ListAuditParams['result'],
  trigger: triggerFilter.value || undefined,
  since: sinceIso.value || undefined,
}))

const { data, isPending, isFetching } = useQuery({
  queryKey: computed(() => auditKeys.list(queryParams.value)),
  queryFn: ({ signal }) => listAuditEvents(queryParams.value, signal),
})

const events = computed(() => data.value?.events ?? [])
// What the server counted for this query: the whole log when nothing is set, the matching set once
// a facet is. Either way it is the number the pager walks through.
const matchingTotal = computed(() => data.value?.meta.total ?? 0)
const hasMore = computed(() => events.value.length >= limit.value)

function loadOlder() {
  limit.value += PAGE_SIZE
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
      (e.runId ?? '').toLowerCase().includes(q),
  )
})

// Facet option lists. No counts anywhere on this bar: the only rows the browser holds are the
// current page, so any number it computed would describe that page while appearing to describe
// the log.
// Every key spelled out rather than interpolated, so the i18n linter can see which ones are used —
// the same rule useAuditResultLabel follows. These are the closed vocabularies the API defines, so
// listing them beats deriving them from the loaded page, which would offer only the values that
// happen to be on screen and hide the rest.
const targetTypeOptions = computed(() => [
  { value: 'service', label: t('activity.targetType.service') },
  { value: 'compose_service', label: t('activity.targetType.compose_service') },
  { value: 'container', label: t('activity.targetType.container') },
  { value: 'node', label: t('activity.targetType.node') },
  { value: 'agent', label: t('activity.targetType.agent') },
  { value: 'agent_token', label: t('activity.targetType.agent_token') },
  { value: 'job', label: t('activity.targetType.job') },
  { value: 'network', label: t('activity.targetType.network') },
  { value: 'volume', label: t('activity.targetType.volume') },
  { value: 'config', label: t('activity.targetType.config') },
  { value: 'secret', label: t('activity.targetType.secret') },
])

const nodeOptions = computed(() =>
  namedNodes.value.map((node) => ({ value: node.id, label: node.label })),
)

// The one axis with no vocabulary to enumerate: action names are minted by whatever emitted the
// event, so the menu offers the ones the loaded page actually contains. Loading older events
// widens it.
const actionOptions = computed(() => {
  const seen = [...new Set(events.value.map((event) => event.action))].sort()

  return seen.map((value) => ({ value, label: value.replace(/[._]/g, ' ') }))
})

const resultOptions = computed(() =>
  RESULTS.map((value) => ({ value, label: auditResultLabel(value) })),
)

const triggerOptions = computed(() => [
  { value: 'manual', label: t('activity.trigger.manual') },
  { value: 'schedule', label: t('activity.trigger.schedule') },
  { value: 'api_token', label: t('activity.trigger.api_token') },
])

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
        <div class="filter-facets">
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
        </div>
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
          :loading="isFetching"
          :has-more="hasMore"
          @load-more="loadOlder"
        />
      </template>
      <EmptyState
        v-else
        variant="plain"
        :heading="t('activity.page.empty.heading')"
        :cta-label="t('activity.page.empty.cta')"
        @cta="clearFilters"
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

/* The six facets wrap as a unit after the separator, rather than stranding one chip on a line. */
.filter-facets {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  flex-wrap: wrap;
}


.card {
  background: var(--surface-2);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
}
</style>
