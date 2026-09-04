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
import { ref, computed, useTemplateRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { useQuery } from '@tanstack/vue-query'
import { FilterX, Search } from '@lucide/vue'
import { containerKeys, listContainers } from '@/api/containers'
import { serviceKeys, listServices } from '@/api/services'
import { agentKeys, listAgents } from '@/api/agents'
import { nodeKeys, listNodes } from '@/api/nodes'
import ContainerCard from '@/components/ContainerCard.vue'
import type { CardWorkload } from '@/components/ContainerCard.vue'
import SkeletonCard from '@/components/SkeletonCard.vue'
import EmptyState from '@/components/EmptyState.vue'
import FilterSheet from '@/components/FilterSheet.vue'
import { composeWorkloadId } from '@/lib/workloadId'
import { useListRowFocus, SHORTCUT_ROW_ATTR } from '@/composables/useListRowFocus'
import { useShortcutContext } from '@/composables/useShortcutContext'

const { t } = useI18n()

type Filter = 'all' | 'running' | 'not-running'

const searchQuery = ref('')
const activeFilter = ref<Filter>('all')

const { data, isPending, isError } = useQuery({
  queryKey: containerKeys.list(),
  queryFn: ({ signal }) => listContainers({ limit: 200 }, signal),
})

const { data: servicesData } = useQuery({
  queryKey: serviceKeys.list(),
  queryFn: ({ signal }) => listServices({ limit: 200 }, signal),
})

const { data: agentsData } = useQuery({
  queryKey: agentKeys.list(),
  queryFn: ({ signal }) => listAgents(signal),
})

useQuery({
  queryKey: nodeKeys.list(),
  queryFn: ({ signal }) => listNodes({}, signal),
})

// fallow-ignore-next-line complexity
const offlineNodeIds = computed<Set<string>>(() => {
  const ids = new Set<string>()
  for (const agent of agentsData.value ?? []) {
    if (agent.status === 'offline' && agent.nodeId) {
      ids.add(agent.nodeId)
    }
  }
  return ids
})

const serviceMap = computed<Map<string, string>>(() => {
  const m = new Map<string, string>()
  for (const svc of servicesData.value?.items ?? []) {
    m.set(svc.serviceId, svc.name)
  }
  return m
})

// fallow-ignore-next-line complexity
const serviceUpdateMap = computed<Map<string, string | undefined>>(() => {
  const m = new Map<string, string | undefined>()
  for (const svc of servicesData.value?.items ?? []) {
    m.set(svc.serviceId, svc.updateState ?? undefined)
  }
  return m
})

// fallow-ignore-next-line complexity
const serviceDecisionMap = computed<Map<string, string | undefined>>(() => {
  const m = new Map<string, string | undefined>()
  for (const svc of servicesData.value?.items ?? []) {
    m.set(svc.serviceId, svc.decision ?? undefined)
  }
  return m
})

// fallow-ignore-next-line complexity
const serviceReasonMap = computed<Map<string, string | undefined>>(() => {
  const m = new Map<string, string | undefined>()
  for (const svc of servicesData.value?.items ?? []) {
    m.set(svc.serviceId, svc.reason ?? undefined)
  }
  return m
})

const containers = computed(() => data.value?.items ?? [])

// fallow-ignore-next-line complexity
const filtered = computed(() => {
  let list = containers.value

  if (searchQuery.value.trim()) {
    const q = searchQuery.value.trim().toLowerCase()
    list = list.filter(
      // fallow-ignore-next-line complexity
      (c) =>
        c.name.toLowerCase().includes(q) ||
        c.imageRef.toLowerCase().includes(q) ||
        (c.nodeId?.toLowerCase().includes(q) ?? false) ||
        (c.serviceId ? (serviceMap.value.get(c.serviceId) ?? '').toLowerCase().includes(q) : false),
    )
  }

  if (activeFilter.value === 'running') {
    list = list.filter((c) => c.status === 'running')
  } else if (activeFilter.value === 'not-running') {
    list = list.filter((c) => c.status !== 'running')
  }

  return list
})

// No `open`: a card is a role="button" and owns Enter itself, so Enter on a focused card runs the
// card's own handler — including its rule about whether the destination is the owning Swarm workload
// or the container. Repeating that rule here would be a second answer that can disagree with it.
const { rowTabIndex } = useListRowFocus({
  rows: () => filtered.value.map((container) => container.containerId),
})

// `/` lands in this page's own filter rather than the command palette.
const searchRef = useTemplateRef<HTMLInputElement>('searchRef')
useShortcutContext().registerSearchInput(() => searchRef.value)

const tallies = computed(() => ({
  all: containers.value.length,
  running: containers.value.filter((c) => c.status === 'running').length,
  'not-running': containers.value.filter((c) => c.status !== 'running').length,
}))

// Strip Swarm-task suffix: "service.slot.taskid" → "service"
const TASK_NAME_RE = /^(.+)\.(\d+)\.([a-z0-9]+)$/

function baseWorkloadName(name: string): string {
  const m = TASK_NAME_RE.exec(name)
  return m ? m[1]! : name
}

// fallow-ignore-next-line complexity
function workloadFor(container: typeof containers.value[number]): CardWorkload | undefined {
  if (container.serviceId) {
    const name = serviceMap.value.get(container.serviceId) ?? container.serviceId
    const updateStatus = serviceUpdateMap.value.get(container.serviceId)
    const decision = serviceDecisionMap.value.get(container.serviceId)
    const reason = serviceReasonMap.value.get(container.serviceId)
    return { id: name, routeId: container.serviceId, type: 'swarm', updateStatus, decision, reason }
  }
  // Both labels or neither: com.docker.compose.project alone says a container was once associated
  // with a project, not that Compose owns it now — anything can set that label. Grouping a
  // project-label-only container under Compose would promise a service that has no entry to
  // reconcile it.
  if (container.composeProject && container.composeService) {
    // routeId is the encoded identity, not the display label: a Compose service is
    // (node, project, service), and "media/web" is neither addressable nor unambiguous — two nodes
    // can each run a project called media. Linking with the label produced a URL that went nowhere.
    return {
      id: `${container.composeProject}/${container.composeService}`,
      routeId: container.agentId
        ? composeWorkloadId(container.agentId, container.composeProject, container.composeService)
        : undefined,
      type: 'compose',
    }
  }
  return { id: baseWorkloadName(container.name), type: 'standalone' }
}

function clearFilters() {
  searchQuery.value = ''
  activeFilter.value = 'all'
}
</script>

<template>
  <div class="containers">
    <header class="containers__header">
      <div>
        <h1 class="containers__title">
          {{ t('containers.page.heading') }}
        </h1>
        <p class="containers__sub">
          {{ t('containers.page.sub') }}
        </p>
      </div>
    </header>

    <div
      class="filterbar"
      role="group"
      :aria-label="t('containers.page.filterAriaLabel')"
    >
      <div class="search-wrap">
        <Search
          class="search-wrap__icon"
          :size="15"
          :stroke-width="1.75"
          aria-hidden="true"
        />
        <input
          ref="searchRef"
          v-model="searchQuery"
          class="search-wrap__input"
          :placeholder="t('containers.page.searchPlaceholder')"
          :aria-label="t('containers.page.searchAriaLabel')"
          type="search"
        >
      </div>

      <!-- Inline on a wide viewport, behind one "Filters (n)" button on a phone. The search box
           beside it stays visible either way. -->
      <FilterSheet
        :label="t('containers.page.filtersSheetTitle')"
        :active-count="activeFilter === 'all' ? 0 : 1"
      >
        <div class="filter-chips">
          <button
            class="chip"
            :class="{ 'chip--active': activeFilter === 'all' }"
            :aria-pressed="activeFilter === 'all'"
            @click="activeFilter = 'all'"
          >
            {{ t('containers.page.filter.all') }} <span class="chip__tally">{{ tallies.all }}</span>
          </button>
          <button
            class="chip"
            :class="{ 'chip--active': activeFilter === 'running' }"
            :aria-pressed="activeFilter === 'running'"
            @click="activeFilter = 'running'"
          >
            {{ t('containers.page.filter.running') }} <span class="chip__tally">{{ tallies.running }}</span>
          </button>
          <button
            class="chip"
            :class="{ 'chip--active': activeFilter === 'not-running' }"
            :aria-pressed="activeFilter === 'not-running'"
            @click="activeFilter = 'not-running'"
          >
            {{ t('containers.page.filter.notRunning') }} <span class="chip__tally">{{ tallies['not-running'] }}</span>
          </button>
        </div>
      </FilterSheet>

      <span class="fb-count">{{ filtered.length }} {{ t('common.of') }} {{ containers.length }}</span>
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
      {{ t('containers.page.error') }}
    </div>

    <template v-else-if="filtered.length">
      <div
        class="containers__grid"
        role="list"
        :aria-label="t('containers.page.listAriaLabel')"
      >
        <ContainerCard
          v-for="container in filtered"
          :key="container.containerId"
          :container="container"
          :stale="container.nodeId ? offlineNodeIds.has(container.nodeId) : false"
          :workload="workloadFor(container)"
          v-bind="{ [SHORTCUT_ROW_ATTR]: container.containerId }"
          :tabindex="rowTabIndex(container.containerId)"
        />
      </div>
    </template>

    <EmptyState
      v-else
      :heading="t('containers.page.empty.noMatch.heading')"
      :cta-label="t('containers.page.empty.noMatch.cta')"
      @cta="clearFilters"
    >
      <template #icon>
        <FilterX :size="20" />
      </template>
    </EmptyState>
  </div>
</template>

<style scoped>
.containers {
  display: flex;
  flex-direction: column;
}

.containers__header {
  display: flex;
  align-items: flex-end;
  gap: var(--space-4);
  margin-bottom: var(--space-5);
  line-height: normal;
}

.containers__title {
  font-size: var(--text-3xl);
  font-weight: var(--weight-semibold);
  color: var(--fg);
  margin: 0;
  letter-spacing: -0.01em;
}

.containers__sub {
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

.search-wrap {
  position: relative;
  flex: 1;
  max-width: 320px;
}

.search-wrap__icon {
  position: absolute;
  left: var(--space-2-5);
  top: 50%;
  transform: translateY(-50%);
  color: var(--fg-faint);
  pointer-events: none;
}

.search-wrap__input {
  width: 100%;
  height: 30px;
  padding: 0 var(--space-3) 0 32px;
  border: 1px solid var(--border-default);
  border-radius: var(--radius-md);
  background: var(--surface-2);
  color: var(--fg);
  font-family: var(--font-mono);
  font-size: var(--text-caption);
  outline: none;
}

.search-wrap__input::placeholder {
  font-family: var(--font-sans);
  color: var(--fg-faint);
}

.search-wrap__input:focus {
  border-color: var(--ring);
}

.filter-chips {
  display: flex;
  gap: var(--space-2);
  /* Wraps: inside the filter sheet this row has only a phone's width to itself, and a chip row that
     cannot wrap becomes a horizontal scroll inside a bottom sheet. */
  flex-wrap: wrap;
}

.chip {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  height: 30px;
  padding: 0 var(--space-3);
  font-size: var(--text-caption);
  font-weight: var(--weight-semibold);
  border-radius: var(--radius-full);
  border: 1px solid var(--border-default);
  background: var(--surface-2);
  color: var(--fg-muted);
  cursor: pointer;
  transition:
    background var(--dur-fast) var(--ease-out),
    color var(--dur-fast) var(--ease-out);
}

.chip:hover {
  background: var(--surface-3);
  color: var(--fg);
}

.chip--active {
  background: var(--primary-bg);
  border-color: var(--primary-border);
  color: var(--primary);
}

.chip__tally {
  font-family: var(--font-mono);
  font-size: var(--text-micro);
  font-weight: var(--weight-semibold);
  opacity: 0.8;
}

.fb-count {
  font-size: var(--text-caption);
  color: var(--fg-faint);
  margin-left: auto;
}

.containers__grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(340px, 100%), 1fr));
  gap: var(--space-3-5);
}

.containers__error {
  color: var(--danger);
  font-size: var(--text-sm);
}
</style>
