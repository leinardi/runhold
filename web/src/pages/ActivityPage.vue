<script setup lang="ts">
import { ref, computed } from 'vue'
import { useQuery } from '@tanstack/vue-query'
import { Download, History } from '@lucide/vue'
import { auditKeys, listAuditEvents } from '@/api/audit'
import ActivityListHeader from '@/components/ActivityListHeader.vue'
import ActivityRow from '@/components/ActivityRow.vue'
import SearchInput from '@/components/SearchInput.vue'
import EmptyState from '@/components/EmptyState.vue'
import SkeletonCard from '@/components/SkeletonCard.vue'

const searchQuery = ref('')

const { data, isPending } = useQuery({
  queryKey: auditKeys.list({ limit: 100 }),
  queryFn: ({ signal }) => listAuditEvents({ limit: 100 }, signal),
})

const events = computed(() => data.value?.events ?? [])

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
      e.targetType.toLowerCase().includes(q),
  )
})

function clearFilters() {
  searchQuery.value = ''
}
</script>

<template>
  <div class="activity">
    <div class="page-head">
      <div>
        <h1>Activity</h1>
        <p class="sub">
          The audit/event log — who did what, when, and the result. DriftLock has privileged
          access to Docker, so every action lands here.
        </p>
      </div>
      <div class="actions">
        <button
          class="act-btn secondary"
          disabled
        >
          <Download :size="15" />
          Export
        </button>
      </div>
    </div>

    <div
      class="filterbar"
      role="group"
      aria-label="Filter activity"
    >
      <SearchInput
        v-model="searchQuery"
        placeholder="Filter by actor, action, target…"
        :max-width="260"
      />
      <span class="fb-count">{{ filtered.length }} of {{ events.length }}</span>
    </div>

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
      </template>
      <EmptyState
        v-else
        variant="plain"
        heading="No activity in this range."
        cta-label="Clear filter"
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

.filterbar {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  margin-bottom: var(--space-3-5);
  flex-wrap: wrap;
}

.fb-count {
  font-size: var(--text-caption);
  color: var(--fg-faint);
  margin-left: auto;
}

.card {
  background: var(--surface-2);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
}
</style>
