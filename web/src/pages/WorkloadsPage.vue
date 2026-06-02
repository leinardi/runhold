<script setup lang="ts">
import { ref, computed } from 'vue'
import { useQuery } from '@tanstack/vue-query'
import { Search } from '@lucide/vue'
import { queryKeys } from '@/composables/useQueryKeys'
import { listServices } from '@/api/services'
import WorkloadCard from '@/components/WorkloadCard.vue'
import SkeletonCard from '@/components/SkeletonCard.vue'
import EmptyState from '@/components/EmptyState.vue'

type Filter = 'all' | 'attention' | 'updates'

const searchQuery = ref('')
const activeFilter = ref<Filter>('all')

const { data, isPending, isError } = useQuery({
  queryKey: queryKeys.services(),
  queryFn: () => listServices({ limit: 200 }),
})

const services = computed(() => data.value?.services ?? [])

const filtered = computed(() => {
  let list = services.value

  if (searchQuery.value.trim()) {
    const q = searchQuery.value.trim().toLowerCase()
    list = list.filter((s) => s.name.toLowerCase().includes(q) || s.image_ref.toLowerCase().includes(q))
  }

  if (activeFilter.value === 'attention') {
    list = list.filter((s) => {
      const running = s.replicas_running ?? 0
      const desired = s.replicas_desired ?? 0
      return running < desired
    })
  }

  return list
})

const tallies = computed(() => ({
  all: services.value.length,
  attention: services.value.filter((s) => (s.replicas_running ?? 0) < (s.replicas_desired ?? 0)).length,
}))
</script>

<template>
  <div class="workloads">
    <header class="workloads__header">
      <h1 class="workloads__title">
        Workloads
      </h1>
    </header>

    <div class="workloads__bar">
      <div class="search-wrap">
        <Search
          class="search-wrap__icon"
          :size="15"
          :stroke-width="1.75"
          aria-hidden="true"
        />
        <input
          v-model="searchQuery"
          class="search-wrap__input"
          placeholder="Search workloads…"
          aria-label="Search workloads"
          type="search"
        >
      </div>

      <div class="filter-chips">
        <button
          class="chip"
          :class="{ 'chip--active': activeFilter === 'all' }"
          @click="activeFilter = 'all'"
        >
          All <span class="chip__tally">{{ tallies.all }}</span>
        </button>
        <button
          class="chip"
          :class="{ 'chip--active': activeFilter === 'attention' }"
          @click="activeFilter = 'attention'"
        >
          Needs attention <span class="chip__tally">{{ tallies.attention }}</span>
        </button>
      </div>
    </div>

    <template v-if="isPending">
      <div class="workloads__grid">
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
      <div class="workloads__grid">
        <WorkloadCard
          v-for="service in filtered"
          :key="service.service_id"
          :service="service"
        />
      </div>
    </template>

    <EmptyState
      v-else
      heading="No workloads found"
      :body="searchQuery ? 'Try a different search term.' : 'No services are running in this cluster.'"
    />
  </div>
</template>

<style scoped>
.workloads {
  display: flex;
  flex-direction: column;
  gap: var(--space-5);
}

.workloads__header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.workloads__title {
  font-size: var(--text-2xl);
  font-weight: 700;
  color: var(--fg);
  margin: 0;
}

.workloads__bar {
  display: flex;
  align-items: center;
  gap: var(--space-4);
  flex-wrap: wrap;
}

.search-wrap {
  position: relative;
  flex: 1;
  max-width: 320px;
}

.search-wrap__icon {
  position: absolute;
  left: 10px;
  top: 50%;
  transform: translateY(-50%);
  color: var(--fg-faint);
  pointer-events: none;
}

.search-wrap__input {
  width: 100%;
  height: 34px;
  padding: 0 var(--space-3) 0 34px;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
  background: var(--surface-3);
  color: var(--fg);
  font-size: var(--text-sm);
  outline: none;
}

.search-wrap__input:focus {
  border-color: var(--ring);
  box-shadow: 0 0 0 2px var(--ring-muted, oklch(from var(--ring) l c h / 0.25));
}

.filter-chips {
  display: flex;
  gap: var(--space-2);
}

.chip {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 5px 12px;
  border-radius: var(--radius-full);
  border: 1px solid var(--border-default);
  background: var(--surface-3);
  color: var(--fg-muted);
  font-size: var(--text-sm);
  font-weight: 500;
  cursor: pointer;
  transition:
    background var(--dur-fast) var(--ease-out),
    color var(--dur-fast) var(--ease-out);
}

.chip:hover {
  background: var(--surface-2);
  color: var(--fg);
}

.chip--active {
  background: var(--primary-bg);
  border-color: var(--primary-border);
  color: var(--primary);
}

.chip__tally {
  font-size: var(--text-xs);
  background: var(--surface-2);
  border-radius: var(--radius-full);
  padding: 0 6px;
}

.chip--active .chip__tally {
  background: var(--primary-bg);
}

.workloads__grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(340px, 1fr));
  gap: var(--space-4);
}

.workloads__error {
  color: var(--danger);
  font-size: var(--text-sm);
}
</style>
