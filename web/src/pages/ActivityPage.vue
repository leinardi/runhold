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
import { ref, computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useQuery } from '@tanstack/vue-query'
import { Download, History } from '@lucide/vue'
import { auditKeys, listAuditEvents } from '@/api/audit'
import ActivityListHeader from '@/components/ActivityListHeader.vue'
import ActivityRow from '@/components/ActivityRow.vue'
import SearchInput from '@/components/SearchInput.vue'
import EmptyState from '@/components/EmptyState.vue'
import SkeletonCard from '@/components/SkeletonCard.vue'
import Pager from '@/components/Pager.vue'
import BlockedBtn from '@/components/BlockedBtn.vue'

const { t } = useI18n()

const PAGE_SIZE = 100

const searchQuery = ref('')
const limit = ref(PAGE_SIZE)

const { data, isPending, isFetching } = useQuery({
  queryKey: computed(() => auditKeys.list({ limit: limit.value })),
  queryFn: ({ signal }) => listAuditEvents({ limit: limit.value }, signal),
})

const events = computed(() => data.value?.events ?? [])
const hasMore = computed(() => events.value.length >= limit.value)

function loadOlder() {
  limit.value += PAGE_SIZE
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

    <div
      class="filterbar"
      role="group"
      :aria-label="t('activity.page.filterAriaLabel')"
    >
      <SearchInput
        v-model="searchQuery"
        :placeholder="t('activity.page.searchPlaceholder')"
        :max-width="260"
      />
      <span class="fb-count">{{ filtered.length }} {{ t('common.of') }} {{ events.length }}</span>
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
