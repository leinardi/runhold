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
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { useQuery } from '@tanstack/vue-query'
import { Boxes, FilterX } from '@lucide/vue'
import { serviceKeys, listServices } from '@/api/services'
import { nodeKeys, listNodes } from '@/api/nodes'
import { useOfflineAgents } from '@/composables/useOfflineAgents'
import { useServiceNodes } from '@/composables/useServiceNodes'
import { serviceStatus } from '@/lib/serviceStatus'
import WorkloadCard from '@/components/WorkloadCard.vue'
import SkeletonCard from '@/components/SkeletonCard.vue'
import EmptyState from '@/components/EmptyState.vue'
import SearchInput from '@/components/SearchInput.vue'
import FilterChip from '@/components/FilterChip.vue'

const { t } = useI18n()
const route = useRoute()

type Filter = 'all' | 'attention' | 'updates'

const VALID_FILTERS = new Set<Filter>(['all', 'attention', 'updates'])

function routeFilter(): Filter {
  const raw = route.query.filter
  const value = Array.isArray(raw) ? raw[0] : raw
  return value && VALID_FILTERS.has(value as Filter) ? (value as Filter) : 'all'
}

const searchQuery = ref('')
const activeFilter = ref<Filter>(routeFilter())

const { data, isPending, isError } = useQuery({
  queryKey: serviceKeys.list(),
  queryFn: ({ signal }) => listServices({ limit: 200 }, signal),
})

const { offlineAgents } = useOfflineAgents()
const { byService: nodeMap, reachableByService } = useServiceNodes()

const { data: nodesData } = useQuery({
  queryKey: nodeKeys.list(),
  queryFn: ({ signal }) => listNodes({}, signal),
})

const nodeHostnameById = computed(() => {
  const m = new Map<string, string>()
  for (const n of nodesData.value ?? []) m.set(n.nodeId, n.hostname)
  return m
})

const services = computed(() => data.value?.items ?? [])

const offlineNodeIds = computed(() => new Set(offlineAgents.value.map((a) => a.nodeId).filter(Boolean)))

// Backend flags is authoritative when present (groupServiceNodeIDs in
// internal/api/services/handler.go) — checked first so this fails closed while the client-side
// task/node join below is still pending or has errored (both default to empty arrays, which would
// otherwise read as "not stale"). The client-side join only considers each service's *current*
// allocation (reachableByService, desiredState === 'running'), not retained historical tasks —
// otherwise a service rescheduled off a since-offline node would keep tripping this on its old
// task history.
const staleServiceIds = computed(() => {
  const stale = new Set<string>()
  for (const service of services.value) {
    if (service.flags?.includes('agent-offline')) stale.add(service.serviceId)
  }
  for (const [serviceId, nodes] of reachableByService.value) {
    if (nodes.some((n) => offlineNodeIds.value.has(n))) stale.add(serviceId)
  }
  return stale
})

const UPDATE_STATES_AVAILABLE = new Set(['update-available'])

const tallies = computed(() => ({
  all: services.value.length,
  attention: services.value.filter(
    (s) => serviceStatus(s) === 'failed' || s.flags?.includes('rollback-detected'),
  ).length,
  updates: services.value.filter((s) => UPDATE_STATES_AVAILABLE.has(s.updateState ?? '')).length,
}))

const filtered = computed(() => {
  let list = services.value

  if (searchQuery.value.trim()) {
    const q = searchQuery.value.trim().toLowerCase()
    // fallow-ignore-next-line complexity
    list = list.filter((s) => {
      if (s.name.toLowerCase().includes(q)) return true
      if (s.imageRef.toLowerCase().includes(q)) return true
      if ((s.stackName ?? '').toLowerCase().includes(q)) return true
      const nodeIds = nodeMap.value.get(s.serviceId) ?? []
      return nodeIds.some((id) => (nodeHostnameById.value.get(id) ?? '').toLowerCase().includes(q))
    })
  }

  if (activeFilter.value === 'attention') {
    list = list.filter(
      (s) => serviceStatus(s) === 'failed' || s.flags?.includes('rollback-detected'),
    )
  } else if (activeFilter.value === 'updates') {
    list = list.filter((s) => UPDATE_STATES_AVAILABLE.has(s.updateState ?? ''))
  }

  return list
})

function clearFilters() {
  searchQuery.value = ''
  activeFilter.value = 'all'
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
        v-model="searchQuery"
        :placeholder="t('workloads.page.searchPlaceholder')"
        variant="filter"
        :max-width="240"
      />

      <div class="filter-chips">
        <FilterChip
          :active="activeFilter === 'all'"
          :count="tallies.all"
          @click="activeFilter = 'all'"
        >
          {{ t('workloads.page.filter.all') }}
        </FilterChip>
        <FilterChip
          :active="activeFilter === 'attention'"
          :count="tallies.attention"
          @click="activeFilter = 'attention'"
        >
          {{ t('workloads.page.filter.attention') }}
        </FilterChip>
        <FilterChip
          :active="activeFilter === 'updates'"
          :count="tallies.updates"
          @click="activeFilter = 'updates'"
        >
          {{ t('workloads.page.filter.updates') }}
        </FilterChip>
      </div>

      <span class="fb-count">{{ filtered.length }} {{ t('common.of') }} {{ services.length }}</span>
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

    <template v-else-if="filtered.length">
      <div
        class="cardgrid"
        role="list"
        :aria-label="t('workloads.page.listAriaLabel')"
      >
        <WorkloadCard
          v-for="service in filtered"
          :key="service.serviceId"
          :service="service"
          :stale="staleServiceIds.has(service.serviceId)"
          :node-ids="nodeMap.get(service.serviceId) ?? []"
        />
      </div>
    </template>

    <!-- filtered to zero -->
    <EmptyState
      v-else-if="services.length > 0"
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

.workloads__error {
  color: var(--danger);
  font-size: var(--text-sm);
}
</style>
