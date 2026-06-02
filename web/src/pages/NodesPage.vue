<script setup lang="ts">
import { ref, computed } from 'vue'
import { useQuery } from '@tanstack/vue-query'
import { queryKeys } from '@/composables/useQueryKeys'
import { listNodes } from '@/api/nodes'
import NodeCard from '@/components/NodeCard.vue'
import SkeletonCard from '@/components/SkeletonCard.vue'
import EmptyState from '@/components/EmptyState.vue'

type Filter = 'all' | 'online' | 'offline'
const activeFilter = ref<Filter>('all')

const { data, isPending, isError } = useQuery({
  queryKey: queryKeys.nodes(),
  queryFn: () => listNodes(),
})

const nodes = computed(() => data.value?.nodes ?? [])

const filtered = computed(() => {
  if (activeFilter.value === 'online') return nodes.value.filter((n) => n.status === 'ready')
  if (activeFilter.value === 'offline') return nodes.value.filter((n) => n.status !== 'ready')
  return nodes.value
})

const tallies = computed(() => ({
  all: nodes.value.length,
  online: nodes.value.filter((n) => n.status === 'ready').length,
  offline: nodes.value.filter((n) => n.status !== 'ready').length,
}))
</script>

<template>
  <div class="nodes">
    <header class="nodes__header">
      <h1 class="nodes__title">
        Nodes
      </h1>
    </header>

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
        :class="{ 'chip--active': activeFilter === 'online' }"
        @click="activeFilter = 'online'"
      >
        Online <span class="chip__tally">{{ tallies.online }}</span>
      </button>
      <button
        class="chip"
        :class="{ 'chip--active': activeFilter === 'offline' }"
        @click="activeFilter = 'offline'"
      >
        Offline <span class="chip__tally">{{ tallies.offline }}</span>
      </button>
    </div>

    <template v-if="isPending">
      <div class="nodes__grid">
        <SkeletonCard
          v-for="i in 4"
          :key="i"
        />
      </div>
    </template>

    <div
      v-else-if="isError"
      class="nodes__error"
    >
      Failed to load nodes.
    </div>

    <template v-else-if="filtered.length">
      <div class="nodes__grid">
        <NodeCard
          v-for="node in filtered"
          :key="node.node_id"
          :node="node"
        />
      </div>
    </template>

    <EmptyState
      v-else
      heading="No nodes found"
      body="No Swarm nodes are currently enrolled."
    />
  </div>
</template>

<style scoped>
.nodes {
  display: flex;
  flex-direction: column;
  gap: var(--space-5);
}

.nodes__header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.nodes__title {
  font-size: var(--text-2xl);
  font-weight: 700;
  color: var(--fg);
  margin: 0;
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
  transition: background var(--dur-fast) var(--ease-out), color var(--dur-fast) var(--ease-out);
}

.chip:hover { background: var(--surface-2); color: var(--fg); }
.chip--active { background: var(--primary-bg); border-color: var(--primary-border); color: var(--primary); }
.chip__tally { font-size: var(--text-xs); background: var(--surface-2); border-radius: var(--radius-full); padding: 0 6px; }

.nodes__grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(300px, 1fr));
  gap: var(--space-4);
}

.nodes__error { color: var(--danger); font-size: var(--text-sm); }
</style>
