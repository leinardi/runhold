<script setup lang="ts">
import { ref, computed } from 'vue'
import { useQuery } from '@tanstack/vue-query'
import { Search } from '@lucide/vue'
import { queryKeys } from '@/composables/useQueryKeys'
import { listContainers } from '@/api/containers'
import ContainerCard from '@/components/ContainerCard.vue'
import SkeletonCard from '@/components/SkeletonCard.vue'
import EmptyState from '@/components/EmptyState.vue'

type Filter = 'all' | 'running' | 'stopped'

const searchQuery = ref('')
const activeFilter = ref<Filter>('all')

const { data, isPending, isError } = useQuery({
  queryKey: queryKeys.containers(),
  queryFn: () => listContainers({ limit: 200 }),
})

const containers = computed(() => data.value?.containers ?? [])

const filtered = computed(() => {
  let list = containers.value

  if (searchQuery.value.trim()) {
    const q = searchQuery.value.trim().toLowerCase()
    list = list.filter(
      (c) => c.name.toLowerCase().includes(q) || c.image_ref.toLowerCase().includes(q),
    )
  }

  if (activeFilter.value === 'running') {
    list = list.filter((c) => c.status === 'running')
  } else if (activeFilter.value === 'stopped') {
    list = list.filter((c) => c.status !== 'running')
  }

  return list
})

const tallies = computed(() => ({
  all: containers.value.length,
  running: containers.value.filter((c) => c.status === 'running').length,
  stopped: containers.value.filter((c) => c.status !== 'running').length,
}))
</script>

<template>
  <div class="containers">
    <header class="containers__header">
      <h1 class="containers__title">
        Containers
      </h1>
    </header>

    <div class="containers__bar">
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
          placeholder="Search containers…"
          aria-label="Search containers"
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
          :class="{ 'chip--active': activeFilter === 'running' }"
          @click="activeFilter = 'running'"
        >
          Running <span class="chip__tally">{{ tallies.running }}</span>
        </button>
        <button
          class="chip"
          :class="{ 'chip--active': activeFilter === 'stopped' }"
          @click="activeFilter = 'stopped'"
        >
          Stopped <span class="chip__tally">{{ tallies.stopped }}</span>
        </button>
      </div>
    </div>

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
      Failed to load containers.
    </div>

    <template v-else-if="filtered.length">
      <div class="containers__grid">
        <ContainerCard
          v-for="container in filtered"
          :key="container.container_id"
          :container="container"
        />
      </div>
    </template>

    <EmptyState
      v-else
      heading="No containers found"
      :body="searchQuery ? 'Try a different search term.' : 'No containers are running on enrolled agents.'"
    />
  </div>
</template>

<style scoped>
.containers {
  display: flex;
  flex-direction: column;
  gap: var(--space-5);
}

.containers__header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.containers__title {
  font-size: var(--text-2xl);
  font-weight: 700;
  color: var(--fg);
  margin: 0;
}

.containers__bar {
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

.chip:hover { background: var(--surface-2); color: var(--fg); }
.chip--active { background: var(--primary-bg); border-color: var(--primary-border); color: var(--primary); }

.chip__tally {
  font-size: var(--text-xs);
  background: var(--surface-2);
  border-radius: var(--radius-full);
  padding: 0 6px;
}

.containers__grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(300px, 1fr));
  gap: var(--space-4);
}

.containers__error {
  color: var(--danger);
  font-size: var(--text-sm);
}
</style>
