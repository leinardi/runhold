<script setup lang="ts">
import { ref, computed } from 'vue'
import { useQuery } from '@tanstack/vue-query'
import { queryKeys } from '@/composables/useQueryKeys'
import { listAuditEvents, type ListAuditParams } from '@/api/audit'
import ActivityRow from '@/components/ActivityRow.vue'
import SkeletonCard from '@/components/SkeletonCard.vue'
import EmptyState from '@/components/EmptyState.vue'

const PAGE_SIZE = 50

const filterResult = ref<ListAuditParams['result'] | ''>('')
const filterTargetType = ref('')
const filterAction = ref('')
const filterSince = ref('')
const offset = ref(0)

const queryParams = computed<ListAuditParams>(() => ({
  result: filterResult.value || undefined,
  target_type: filterTargetType.value || undefined,
  action: filterAction.value || undefined,
  since: filterSince.value || undefined,
  limit: PAGE_SIZE,
  offset: offset.value,
}))

const { data, isPending, isError } = useQuery({
  queryKey: computed(() => queryKeys.audit(queryParams.value)),
  queryFn: () => listAuditEvents(queryParams.value),
})

const events = computed(() => data.value?.events ?? [])
const total = computed(() => data.value?.meta.total ?? 0)
const totalPages = computed(() => Math.ceil(total.value / PAGE_SIZE))
const currentPage = computed(() => Math.floor(offset.value / PAGE_SIZE) + 1)

function prevPage() {
  if (offset.value >= PAGE_SIZE) offset.value -= PAGE_SIZE
}

function nextPage() {
  if (offset.value + PAGE_SIZE < total.value) offset.value += PAGE_SIZE
}

function resetFilters() {
  filterResult.value = ''
  filterTargetType.value = ''
  filterAction.value = ''
  filterSince.value = ''
  offset.value = 0
}
</script>

<template>
  <div class="activity">
    <header class="activity__header">
      <h1 class="activity__title">
        Activity
      </h1>
    </header>

    <div class="activity__filters">
      <select
        v-model="filterResult"
        class="filter-select"
        aria-label="Filter by result"
        @change="offset = 0"
      >
        <option value="">
          All results
        </option>
        <option value="success">
          Success
        </option>
        <option value="failure">
          Failure
        </option>
        <option value="partial">
          Partial
        </option>
      </select>

      <select
        v-model="filterTargetType"
        class="filter-select"
        aria-label="Filter by resource type"
        @change="offset = 0"
      >
        <option value="">
          All resources
        </option>
        <option value="service">
          Service
        </option>
        <option value="container">
          Container
        </option>
        <option value="node">
          Node
        </option>
        <option value="agent">
          Agent
        </option>
      </select>

      <input
        v-model="filterAction"
        class="filter-input"
        placeholder="Filter by action…"
        aria-label="Filter by action"
        type="text"
        @input="offset = 0"
      >

      <input
        v-model="filterSince"
        class="filter-input filter-input--date"
        type="datetime-local"
        aria-label="Filter since date"
        @change="offset = 0"
      >

      <button
        class="filter-reset"
        @click="resetFilters"
      >
        Clear
      </button>
    </div>

    <template v-if="isPending">
      <SkeletonCard :rows="8" />
    </template>

    <div
      v-else-if="isError"
      class="activity__error"
    >
      Failed to load audit events.
    </div>

    <template v-else-if="events.length">
      <div class="activity__list">
        <div class="activity__list-header">
          <span />
          <span>Action</span>
          <span>Target</span>
          <span>Actor</span>
          <span>Trigger</span>
          <span>Time</span>
        </div>
        <ActivityRow
          v-for="event in events"
          :key="event.operationId"
          :event="event"
        />
      </div>

      <div class="activity__pagination">
        <span class="activity__pagination-info">
          Page {{ currentPage }} of {{ totalPages }} ({{ total }} events)
        </span>
        <div class="activity__pagination-btns">
          <button
            class="pagination-btn"
            :disabled="offset === 0"
            @click="prevPage"
          >
            Previous
          </button>
          <button
            class="pagination-btn"
            :disabled="offset + PAGE_SIZE >= total"
            @click="nextPage"
          >
            Next
          </button>
        </div>
      </div>
    </template>

    <EmptyState
      v-else
      heading="No activity found"
      body="No audit events match the current filters."
    />
  </div>
</template>

<style scoped>
.activity {
  display: flex;
  flex-direction: column;
  gap: var(--space-5);
}

.activity__header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.activity__title {
  font-size: var(--text-2xl);
  font-weight: 700;
  color: var(--fg);
  margin: 0;
}

.activity__filters {
  display: flex;
  gap: var(--space-3);
  flex-wrap: wrap;
  align-items: center;
}

.filter-select,
.filter-input {
  height: 34px;
  padding: 0 var(--space-3);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
  background: var(--surface-3);
  color: var(--fg);
  font-size: var(--text-sm);
  outline: none;
}

.filter-select:focus,
.filter-input:focus {
  border-color: var(--ring);
}

.filter-input { flex: 1; min-width: 160px; }
.filter-input--date { flex: none; }

.filter-reset {
  font-size: var(--text-sm);
  color: var(--fg-muted);
  background: transparent;
  border: none;
  cursor: pointer;
  padding: 0 var(--space-2);
}

.filter-reset:hover { color: var(--fg); }

.activity__list {
  background: var(--surface-1);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
  overflow: hidden;
}

.activity__list-header {
  display: grid;
  grid-template-columns: 20px 1fr 1fr 1fr 80px 160px;
  gap: var(--space-3);
  padding: 10px var(--space-4);
  font-size: var(--text-xs);
  font-weight: 600;
  color: var(--fg-faint);
  text-transform: uppercase;
  letter-spacing: 0.04em;
  border-bottom: 1px solid var(--border-subtle);
  background: var(--surface-2);
}

.activity__error { color: var(--danger); font-size: var(--text-sm); }

.activity__pagination {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: var(--space-3);
}

.activity__pagination-info {
  font-size: var(--text-sm);
  color: var(--fg-muted);
}

.activity__pagination-btns {
  display: flex;
  gap: var(--space-2);
}

.pagination-btn {
  font-size: var(--text-sm);
  font-weight: 500;
  padding: 6px 14px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-default);
  background: var(--surface-3);
  color: var(--fg-muted);
  cursor: pointer;
  transition: background var(--dur-fast) var(--ease-out), color var(--dur-fast) var(--ease-out);
}

.pagination-btn:hover:not(:disabled) { background: var(--surface-2); color: var(--fg); }
.pagination-btn:disabled { opacity: 0.4; cursor: not-allowed; }
</style>
