<script setup lang="ts">
import { ref, computed } from 'vue'
import { useQuery } from '@tanstack/vue-query'
import { FilterX } from '@lucide/vue'
import { queryKeys } from '@/composables/useQueryKeys'
import { listNodes } from '@/api/nodes'
import NodeCard from '@/components/NodeCard.vue'
import SkeletonCard from '@/components/SkeletonCard.vue'
import EmptyState from '@/components/EmptyState.vue'
import SearchInput from '@/components/SearchInput.vue'
import FilterChip from '@/components/FilterChip.vue'

type AgentFilter = 'all' | 'online' | 'offline'

const searchQuery = ref('')
const agentFilter = ref<AgentFilter>('all')

const { data, isPending, isError } = useQuery({
  queryKey: queryKeys.nodes(),
  queryFn: () => listNodes(),
})

const nodes = computed(() => data.value ?? [])

const filtered = computed(() => {
  let list = nodes.value

  if (searchQuery.value.trim()) {
    const q = searchQuery.value.trim().toLowerCase()
    list = list.filter(
      (n) =>
        n.hostname.toLowerCase().includes(q) ||
        (n.addr ?? '').toLowerCase().includes(q) ||
        n.role.toLowerCase().includes(q),
    )
  }

  if (agentFilter.value === 'online') {
    list = list.filter((n) => n.agentStatus === 'online')
  } else if (agentFilter.value === 'offline') {
    list = list.filter((n) => n.agentStatus !== 'online')
  }

  return list
})

const tallies = computed(() => ({
  all: nodes.value.length,
  online: nodes.value.filter((n) => n.agentStatus === 'online').length,
  offline: nodes.value.filter((n) => n.agentStatus !== 'online').length,
}))

function clearFilters() {
  searchQuery.value = ''
  agentFilter.value = 'all'
}
</script>

<template>
  <div class="nodes">
    <div class="page-head">
      <div>
        <h1>Nodes</h1>
        <p class="sub">
          Swarm node health &amp; agent connectivity · multi-node is first-class
        </p>
      </div>
    </div>

    <div
      class="filterbar"
      role="group"
      aria-label="Filter nodes"
    >
      <SearchInput
        v-model="searchQuery"
        placeholder="Filter by node, address, role…"
        variant="filter"
        :max-width="240"
      />

      <div class="filter-chips">
        <FilterChip
          :active="agentFilter === 'all'"
          :count="tallies.all"
          @click="agentFilter = 'all'"
        >
          All
        </FilterChip>
        <FilterChip
          :active="agentFilter === 'online'"
          :count="tallies.online"
          @click="agentFilter = 'online'"
        >
          Online
        </FilterChip>
        <FilterChip
          :active="agentFilter === 'offline'"
          :count="tallies.offline"
          @click="agentFilter = 'offline'"
        >
          Offline / degraded
        </FilterChip>
      </div>

      <span class="fb-count">{{ filtered.length }} of {{ nodes.length }}</span>
    </div>

    <template v-if="isPending">
      <div class="cardgrid">
        <SkeletonCard
          v-for="i in 3"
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
      <div
        class="cardgrid"
        role="list"
        aria-label="Nodes"
      >
        <NodeCard
          v-for="node in filtered"
          :key="node.nodeId"
          :node="node"
        />
      </div>
    </template>

    <EmptyState
      v-else
      heading="No nodes match this filter."
      cta-label="Clear filters"
      @cta="clearFilters"
    >
      <template #icon>
        <FilterX :size="20" />
      </template>
    </EmptyState>
  </div>
</template>

<style scoped>
.nodes {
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

.nodes__error {
  color: var(--danger);
  font-size: var(--text-sm);
}
</style>
