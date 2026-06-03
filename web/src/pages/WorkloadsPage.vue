<script setup lang="ts">
import { ref, computed } from 'vue'
import { useQuery } from '@tanstack/vue-query'
import { queryKeys } from '@/composables/useQueryKeys'
import { listServices } from '@/api/services'
import WorkloadCard from '@/components/WorkloadCard.vue'
import SkeletonCard from '@/components/SkeletonCard.vue'
import EmptyState from '@/components/EmptyState.vue'
import SearchInput from '@/components/SearchInput.vue'
import FilterChip from '@/components/FilterChip.vue'

type Filter = 'all' | 'attention'

const searchQuery = ref('')
const activeFilter = ref<Filter>('all')

const { data, isPending, isError } = useQuery({
  queryKey: queryKeys.services(),
  queryFn: () => listServices({ limit: 200 }),
})

const services = computed(() => data.value?.items ?? [])

const filtered = computed(() => {
  let list = services.value

  if (searchQuery.value.trim()) {
    const q = searchQuery.value.trim().toLowerCase()
    list = list.filter(
      (s) =>
        s.name.toLowerCase().includes(q) ||
        s.imageRef.toLowerCase().includes(q) ||
        (s.stackName ?? '').toLowerCase().includes(q),
    )
  }

  if (activeFilter.value === 'attention') {
    list = list.filter((s) => (s.replicasRunning ?? 0) < (s.replicasDesired ?? 0))
  }

  return list
})

const tallies = computed(() => ({
  all: services.value.length,
  attention: services.value.filter((s) => (s.replicasRunning ?? 0) < (s.replicasDesired ?? 0)).length,
}))

function clearFilters() {
  searchQuery.value = ''
  activeFilter.value = 'all'
}
</script>

<template>
  <div class="workloads">
    <div class="page-head">
      <div>
        <h1>Workloads</h1>
        <p class="sub">
          Applications running across the cluster · Swarm services, Compose services, and standalone containers
        </p>
      </div>
    </div>

    <div
      class="filterbar"
      role="group"
      aria-label="Filter workloads"
    >
      <SearchInput
        v-model="searchQuery"
        placeholder="Filter by name, image, stack…"
        variant="filter"
        :max-width="240"
      />

      <div class="filter-chips">
        <FilterChip
          :active="activeFilter === 'all'"
          :count="tallies.all"
          @click="activeFilter = 'all'"
        >
          All
        </FilterChip>
        <FilterChip
          :active="activeFilter === 'attention'"
          :count="tallies.attention"
          @click="activeFilter = 'attention'"
        >
          Needs attention
        </FilterChip>
      </div>

      <span class="fb-count">{{ filtered.length }} of {{ services.length }}</span>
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
      Failed to load workloads.
    </div>

    <template v-else-if="filtered.length">
      <div
        class="cardgrid"
        role="list"
        aria-label="Workloads"
      >
        <WorkloadCard
          v-for="service in filtered"
          :key="service.serviceId"
          :service="service"
        />
      </div>
    </template>

    <EmptyState
      v-else
      heading="No workloads match this filter."
      cta-label="Clear filters"
      @cta="clearFilters"
    />
  </div>
</template>

<style scoped>
.workloads {
  display: flex;
  flex-direction: column;
  gap: var(--space-5);
}

.page-head {
  margin-bottom: 0;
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
