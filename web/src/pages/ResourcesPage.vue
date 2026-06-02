<script setup lang="ts">
import { computed, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useQuery } from '@tanstack/vue-query'
import { queryKeys } from '@/composables/useQueryKeys'
import { listNetworks } from '@/api/networks'
import { listVolumes } from '@/api/volumes'
import { listConfigs } from '@/api/configs'
import { listSecrets } from '@/api/secrets'
import EmptyState from '@/components/EmptyState.vue'
import SkeletonCard from '@/components/SkeletonCard.vue'

type ResourceTab = 'networks' | 'volumes' | 'configs' | 'secrets'
const VALID_TABS: ResourceTab[] = ['networks', 'volumes', 'configs', 'secrets']

const route = useRoute()
const router = useRouter()

const activeTab = computed<ResourceTab>(() => {
  const t = route.params['type'] as string
  return VALID_TABS.includes(t as ResourceTab) ? (t as ResourceTab) : 'networks'
})

watch(activeTab, (tab) => {
  if (route.params['type'] !== tab) {
    void router.replace(`/resources/${tab}`)
  }
}, { immediate: true })

const { data: networksData, isPending: networksPending } = useQuery({
  queryKey: queryKeys.networks(),
  queryFn: () => listNetworks(),
  enabled: computed(() => activeTab.value === 'networks'),
})

const { data: volumesData, isPending: volumesPending } = useQuery({
  queryKey: queryKeys.volumes(),
  queryFn: () => listVolumes(),
  enabled: computed(() => activeTab.value === 'volumes'),
})

const { data: configsData, isPending: configsPending } = useQuery({
  queryKey: queryKeys.configs(),
  queryFn: () => listConfigs(),
  enabled: computed(() => activeTab.value === 'configs'),
})

const { data: secretsData, isPending: secretsPending } = useQuery({
  queryKey: queryKeys.secrets(),
  queryFn: () => listSecrets(),
  enabled: computed(() => activeTab.value === 'secrets'),
})

const tabs = computed(() => [
  { key: 'networks' as ResourceTab, label: 'Networks', count: networksData.value?.networks.length ?? 0 },
  { key: 'volumes' as ResourceTab, label: 'Volumes', count: volumesData.value?.volumes.length ?? 0 },
  { key: 'configs' as ResourceTab, label: 'Configs', count: configsData.value?.configs.length ?? 0 },
  { key: 'secrets' as ResourceTab, label: 'Secrets', count: secretsData.value?.secrets.length ?? 0 },
])

const isPending = computed(() => {
  if (activeTab.value === 'networks') return networksPending.value
  if (activeTab.value === 'volumes') return volumesPending.value
  if (activeTab.value === 'configs') return configsPending.value
  return secretsPending.value
})

function formatDate(dateStr: string | null | undefined): string {
  if (!dateStr) return '—'
  return new Date(dateStr).toLocaleDateString()
}
</script>

<template>
  <div class="resources">
    <header class="resources__header">
      <h1 class="resources__title">
        Resources
      </h1>
    </header>

    <div
      class="tab-strip"
      role="tablist"
    >
      <button
        v-for="tab in tabs"
        :key="tab.key"
        class="tab"
        :class="{ 'tab--active': activeTab === tab.key }"
        role="tab"
        :aria-selected="activeTab === tab.key"
        @click="router.push(`/resources/${tab.key}`)"
      >
        {{ tab.label }}
        <span class="tab__count">{{ tab.count }}</span>
      </button>
    </div>

    <template v-if="isPending">
      <SkeletonCard :rows="5" />
    </template>

    <!-- Networks -->
    <template v-else-if="activeTab === 'networks'">
      <template v-if="networksData?.networks.length">
        <div class="tbl">
          <div class="tbl__header">
            <span>Name</span>
            <span>Driver</span>
            <span>Scope</span>
            <span>Attachable</span>
            <span>Internal</span>
          </div>
          <div
            v-for="n in networksData.networks"
            :key="n.network_id"
            class="tbl__row"
          >
            <span class="tbl__cell tbl__cell--mono">{{ n.name }}</span>
            <span class="tbl__cell">{{ n.driver }}</span>
            <span class="tbl__cell">{{ n.scope }}</span>
            <span class="tbl__cell">{{ n.labels?.['com.docker.network.bridge.enable_icc'] ?? '—' }}</span>
            <span class="tbl__cell">{{ n.internal ? 'Yes' : 'No' }}</span>
          </div>
        </div>
      </template>
      <EmptyState
        v-else
        heading="No networks"
        body="No Docker networks found."
      />
    </template>

    <!-- Volumes -->
    <template v-else-if="activeTab === 'volumes'">
      <template v-if="volumesData?.volumes.length">
        <div class="tbl">
          <div class="tbl__header">
            <span>Name</span>
            <span>Driver</span>
            <span>Scope</span>
            <span>Mount point</span>
          </div>
          <div
            v-for="v in volumesData.volumes"
            :key="v.volume_name"
            class="tbl__row"
          >
            <span class="tbl__cell tbl__cell--mono">{{ v.volume_name }}</span>
            <span class="tbl__cell">{{ v.driver }}</span>
            <span class="tbl__cell">{{ v.scope }}</span>
            <span class="tbl__cell tbl__cell--mono tbl__cell--truncate">{{ v.mount_point ?? '—' }}</span>
          </div>
        </div>
      </template>
      <EmptyState
        v-else
        heading="No volumes"
        body="No Docker volumes found on enrolled agents."
      />
    </template>

    <!-- Configs -->
    <template v-else-if="activeTab === 'configs'">
      <template v-if="configsData?.configs.length">
        <div class="tbl">
          <div class="tbl__header">
            <span>Name</span>
            <span>Created</span>
            <span>Updated</span>
          </div>
          <div
            v-for="c in configsData.configs"
            :key="c.config_id"
            class="tbl__row"
          >
            <span class="tbl__cell tbl__cell--mono">{{ c.name }}</span>
            <span class="tbl__cell">{{ formatDate(c.created_at) }}</span>
            <span class="tbl__cell">{{ formatDate(c.updated_at) }}</span>
          </div>
        </div>
      </template>
      <EmptyState
        v-else
        heading="No configs"
        body="No Swarm configs found."
      />
    </template>

    <!-- Secrets -->
    <template v-else-if="activeTab === 'secrets'">
      <template v-if="secretsData?.secrets.length">
        <div class="tbl">
          <div class="tbl__header">
            <span>Name</span>
            <span>Created</span>
            <span>Updated</span>
          </div>
          <div
            v-for="s in secretsData.secrets"
            :key="s.secret_id"
            class="tbl__row"
          >
            <span class="tbl__cell tbl__cell--mono">{{ s.name }}</span>
            <span class="tbl__cell">{{ formatDate(s.created_at) }}</span>
            <span class="tbl__cell">{{ formatDate(s.updated_at) }}</span>
          </div>
        </div>
      </template>
      <EmptyState
        v-else
        heading="No secrets"
        body="No Swarm secrets found."
      />
    </template>
  </div>
</template>

<style scoped>
.resources {
  display: flex;
  flex-direction: column;
  gap: var(--space-5);
}

.resources__header {
  display: flex;
  align-items: center;
}

.resources__title {
  font-size: var(--text-2xl);
  font-weight: 700;
  color: var(--fg);
  margin: 0;
}

.tab-strip {
  display: flex;
  gap: 2px;
  border-bottom: 1px solid var(--border-subtle);
}

.tab {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  padding: 8px 16px;
  font-size: var(--text-sm);
  font-weight: 500;
  color: var(--fg-muted);
  background: transparent;
  border: none;
  border-bottom: 2px solid transparent;
  cursor: pointer;
  margin-bottom: -1px;
  transition: color var(--dur-fast) var(--ease-out);
}

.tab:hover { color: var(--fg); }

.tab--active {
  color: var(--primary);
  border-bottom-color: var(--primary);
}

.tab__count {
  font-size: var(--text-xs);
  background: var(--surface-3);
  border-radius: var(--radius-full);
  padding: 0 6px;
}

.tab--active .tab__count {
  background: var(--primary-bg);
  color: var(--primary);
}

.tbl {
  background: var(--surface-1);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
  overflow: hidden;
}

.tbl__header,
.tbl__row {
  display: grid;
  grid-template-columns: 2fr 1fr 1fr 1fr 1fr;
  gap: var(--space-3);
  padding: 10px var(--space-4);
  align-items: center;
}

.tbl__header {
  font-size: var(--text-xs);
  font-weight: 600;
  color: var(--fg-faint);
  text-transform: uppercase;
  letter-spacing: 0.04em;
  border-bottom: 1px solid var(--border-subtle);
  background: var(--surface-2);
}

.tbl__row {
  font-size: var(--text-sm);
  border-bottom: 1px solid var(--border-subtle);
}

.tbl__row:last-child { border-bottom: none; }
.tbl__row:hover { background: var(--surface-2); }

.tbl__cell--mono { font-family: var(--font-mono); font-size: var(--text-xs); }
.tbl__cell--truncate { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }

/* 3-column tables for configs/secrets */
.tbl:has(.tbl__header > span:nth-child(3):last-child) .tbl__header,
.tbl:has(.tbl__header > span:nth-child(3):last-child) .tbl__row {
  grid-template-columns: 2fr 1fr 1fr;
}

/* 4-column for volumes */
.tbl:has(.tbl__header > span:nth-child(4):last-child) .tbl__header,
.tbl:has(.tbl__header > span:nth-child(4):last-child) .tbl__row {
  grid-template-columns: 2fr 1fr 1fr 2fr;
}

@media (max-width: 768px) {
  .tbl__header,
  .tbl__row {
    grid-template-columns: 1fr 1fr;
  }

  .tbl__header > span:nth-child(n+3),
  .tbl__row > span:nth-child(n+3) {
    display: none;
  }
}
</style>
