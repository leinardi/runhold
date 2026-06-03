<script setup lang="ts">
import { ref, computed } from 'vue'
import { useQuery } from '@tanstack/vue-query'
import { Network, HardDrive, FileCog, KeyRound, Layers, FileJson, Trash2, EyeOff } from '@lucide/vue'
import { TooltipProvider, Tooltip, TooltipTrigger, TooltipContent } from '@/components/ui/tooltip'
import { queryKeys } from '@/composables/useQueryKeys'
import { listNetworks } from '@/api/networks'
import { listVolumes } from '@/api/volumes'
import { listConfigs } from '@/api/configs'
import { listSecrets } from '@/api/secrets'
import SearchInput from '@/components/SearchInput.vue'
import EmptyState from '@/components/EmptyState.vue'

type ResTab = 'networks' | 'volumes' | 'configs' | 'secrets' | 'images'

const RES_TABS: { id: ResTab; label: string; icon: typeof Network }[] = [
  { id: 'networks', label: 'Networks', icon: Network },
  { id: 'volumes', label: 'Volumes', icon: HardDrive },
  { id: 'configs', label: 'Configs', icon: FileCog },
  { id: 'secrets', label: 'Secrets', icon: KeyRound },
  { id: 'images', label: 'Images', icon: Layers },
]

const activeTab = ref<ResTab>('networks')
const searchQuery = ref('')

const { data: networksData } = useQuery({
  queryKey: queryKeys.networks(),
  queryFn: () => listNetworks(),
})
const { data: volumesData } = useQuery({
  queryKey: queryKeys.volumes(),
  queryFn: () => listVolumes(),
})
const { data: configsData } = useQuery({
  queryKey: queryKeys.configs(),
  queryFn: () => listConfigs(),
})
const { data: secretsData } = useQuery({
  queryKey: queryKeys.secrets(),
  queryFn: () => listSecrets(),
})

const networks = computed(() => networksData.value?.items ?? [])
const volumes = computed(() => volumesData.value?.items ?? [])
const configs = computed(() => configsData.value?.items ?? [])
const secrets = computed(() => secretsData.value?.items ?? [])

const tabCounts = computed(() => ({
  networks: networks.value.length,
  volumes: volumes.value.length,
  configs: configs.value.length,
  secrets: secrets.value.length,
  images: 0,
}))

const ql = computed(() => searchQuery.value.trim().toLowerCase())

const filteredNetworks = computed(() =>
  networks.value.filter(
    (n) =>
      !ql.value ||
      n.name.toLowerCase().includes(ql.value) ||
      n.driver.toLowerCase().includes(ql.value) ||
      n.scope.toLowerCase().includes(ql.value),
  ),
)

const filteredVolumes = computed(() =>
  volumes.value.filter(
    (v) =>
      !ql.value ||
      v.volumeName.toLowerCase().includes(ql.value) ||
      v.driver.toLowerCase().includes(ql.value),
  ),
)

const filteredConfigs = computed(() =>
  configs.value.filter((c) => !ql.value || c.name.toLowerCase().includes(ql.value)),
)

const filteredSecrets = computed(() =>
  secrets.value.filter((s) => !ql.value || s.name.toLowerCase().includes(ql.value)),
)

const currentRows = computed(() => {
  switch (activeTab.value) {
    case 'networks': return filteredNetworks.value.length
    case 'volumes': return filteredVolumes.value.length
    case 'configs': return filteredConfigs.value.length
    case 'secrets': return filteredSecrets.value.length
    default: return 0
  }
})

const totalRows = computed(() => tabCounts.value[activeTab.value])

function changeTab(id: ResTab) {
  activeTab.value = id
  searchQuery.value = ''
}

function clearFilters() {
  searchQuery.value = ''
}

function fmtDate(dateStr: string | null | undefined): string {
  if (!dateStr) return '—'
  return new Date(dateStr).toLocaleDateString()
}

function fmtLabels(labels: Record<string, string> | undefined): string[] {
  if (!labels) return []
  return Object.entries(labels).map(([k, v]) => `${k}=${v}`)
}
</script>

<template>
  <TooltipProvider :delay-duration="300">
    <div class="resources">
      <div class="page-head">
        <div>
          <h1>Resources</h1>
          <p class="sub">
            Networks, volumes, configs, secrets, and images · observation and actions together
          </p>
        </div>
      </div>

      <!-- Tab bar -->
      <div
        class="tabs scroll-x"
        style="margin-bottom: 14px"
      >
        <button
          v-for="t in RES_TABS"
          :key="t.id"
          class="tab"
          :class="{ active: activeTab === t.id }"
          @click="changeTab(t.id)"
        >
          <component
            :is="t.icon"
            :size="15"
            :stroke-width="1.75"
          />
          {{ t.label }}
          <span
            class="faint mono"
            style="margin-left: 2px"
          >{{ tabCounts[t.id] }}</span>
        </button>
      </div>

      <!-- Filter bar -->
      <div
        class="filterbar"
        role="group"
        :aria-label="`Filter ${activeTab}`"
      >
        <SearchInput
          v-model="searchQuery"
          :placeholder="`Filter ${activeTab} by name…`"
          variant="filter"
          :max-width="240"
        />
        <span class="fb-count">{{ currentRows }} of {{ totalRows }}</span>
      </div>

      <!-- Networks -->
      <template v-if="activeTab === 'networks'">
        <EmptyState
          v-if="!filteredNetworks.length"
          heading="No networks match this filter."
          cta-label="Clear filters"
          @cta="clearFilters"
        />
        <div
          v-else
          class="card"
          style="overflow: hidden"
        >
          <div class="tbl-wrap">
            <table class="tbl flip">
              <thead>
                <tr>
                  <th>Name</th>
                  <th>Driver</th>
                  <th>Scope</th>
                  <th>Internal</th>
                  <th class="col-actions">
                    Actions
                  </th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="n in filteredNetworks"
                  :key="n.networkId"
                >
                  <th
                    scope="row"
                    data-label="Network"
                    class="rowhead"
                  >
                    {{ n.name }}
                  </th>
                  <td
                    data-label="Driver"
                    class="subtle"
                  >
                    {{ n.driver }}
                  </td>
                  <td
                    data-label="Scope"
                    class="subtle"
                  >
                    {{ n.scope }}
                  </td>
                  <td data-label="Internal">
                    <span class="subtle">{{ n.internal ? 'Yes' : 'No' }}</span>
                  </td>
                  <td class="col-actions">
                    <div
                      class="qa"
                      role="toolbar"
                      aria-label="Resource actions"
                    >
                      <Tooltip>
                        <TooltipTrigger as-child>
                          <button
                            class="iconact"
                            aria-label="Inspect"
                          >
                            <FileJson :size="15" />
                          </button>
                        </TooltipTrigger>
                        <TooltipContent>Inspect</TooltipContent>
                      </Tooltip>
                      <Tooltip>
                        <TooltipTrigger as-child>
                          <button
                            class="iconact"
                            disabled
                            aria-label="Remove"
                          >
                            <Trash2 :size="15" />
                          </button>
                        </TooltipTrigger>
                        <TooltipContent>In use — removal blocked</TooltipContent>
                      </Tooltip>
                    </div>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </template>

      <!-- Volumes -->
      <template v-else-if="activeTab === 'volumes'">
        <EmptyState
          v-if="!filteredVolumes.length"
          heading="No volumes match this filter."
          cta-label="Clear filters"
          @cta="clearFilters"
        />
        <div
          v-else
          class="card"
          style="overflow: hidden"
        >
          <div class="tbl-wrap">
            <table class="tbl flip">
              <thead>
                <tr>
                  <th>Name</th>
                  <th>Driver</th>
                  <th>Scope</th>
                  <th>Mountpoint</th>
                  <th class="col-actions">
                    Actions
                  </th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="v in filteredVolumes"
                  :key="v.volumeName"
                >
                  <th
                    scope="row"
                    data-label="Volume"
                    class="rowhead"
                  >
                    {{ v.volumeName }}
                  </th>
                  <td
                    data-label="Driver"
                    class="subtle"
                  >
                    {{ v.driver }}
                  </td>
                  <td
                    data-label="Scope"
                    class="subtle"
                  >
                    {{ v.scope }}
                  </td>
                  <td
                    data-label="Mountpoint"
                    class="subtle mono res-path"
                  >
                    {{ v.mountPoint ?? '—' }}
                  </td>
                  <td class="col-actions">
                    <div
                      class="qa"
                      role="toolbar"
                      aria-label="Resource actions"
                    >
                      <Tooltip>
                        <TooltipTrigger as-child>
                          <button
                            class="iconact"
                            aria-label="Inspect"
                          >
                            <FileJson :size="15" />
                          </button>
                        </TooltipTrigger>
                        <TooltipContent>Inspect</TooltipContent>
                      </Tooltip>
                      <Tooltip>
                        <TooltipTrigger as-child>
                          <button
                            class="iconact"
                            disabled
                            aria-label="Remove"
                          >
                            <Trash2 :size="15" />
                          </button>
                        </TooltipTrigger>
                        <TooltipContent>In use — removal blocked</TooltipContent>
                      </Tooltip>
                    </div>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </template>

      <!-- Configs -->
      <template v-else-if="activeTab === 'configs'">
        <EmptyState
          v-if="!filteredConfigs.length"
          heading="No configs match this filter."
          cta-label="Clear filters"
          @cta="clearFilters"
        />
        <div
          v-else
          class="card"
          style="overflow: hidden"
        >
          <div class="tbl-wrap">
            <table class="tbl flip">
              <thead>
                <tr>
                  <th>Name</th>
                  <th>Created</th>
                  <th>Labels</th>
                  <th class="col-actions">
                    Actions
                  </th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="c in filteredConfigs"
                  :key="c.configId"
                >
                  <th
                    scope="row"
                    data-label="Config"
                    class="rowhead"
                  >
                    {{ c.name }}
                  </th>
                  <td
                    data-label="Created"
                    class="subtle"
                  >
                    {{ fmtDate(c.createdAt) }}
                  </td>
                  <td data-label="Labels">
                    <template v-if="fmtLabels(c.labels).length">
                      <span
                        v-for="l in fmtLabels(c.labels)"
                        :key="l"
                        class="label-chip mono"
                      >{{ l }}</span>
                    </template>
                    <span
                      v-else
                      class="subtle"
                    >—</span>
                  </td>
                  <td class="col-actions">
                    <div
                      class="qa"
                      role="toolbar"
                      aria-label="Resource actions"
                    >
                      <Tooltip>
                        <TooltipTrigger as-child>
                          <button
                            class="iconact"
                            aria-label="Inspect"
                          >
                            <FileJson :size="15" />
                          </button>
                        </TooltipTrigger>
                        <TooltipContent>Inspect</TooltipContent>
                      </Tooltip>
                      <Tooltip>
                        <TooltipTrigger as-child>
                          <button
                            class="iconact"
                            disabled
                            aria-label="Remove"
                          >
                            <Trash2 :size="15" />
                          </button>
                        </TooltipTrigger>
                        <TooltipContent>In use — removal blocked</TooltipContent>
                      </Tooltip>
                    </div>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </template>

      <!-- Secrets -->
      <template v-else-if="activeTab === 'secrets'">
        <EmptyState
          v-if="!filteredSecrets.length"
          heading="No secrets match this filter."
          cta-label="Clear filters"
          @cta="clearFilters"
        />
        <div
          v-else
          class="card"
          style="overflow: hidden"
        >
          <div class="res-note">
            <EyeOff
              :size="14"
              :stroke-width="1.75"
            />
            Metadata only — secret values are never shown.
          </div>
          <div class="tbl-wrap">
            <table class="tbl flip">
              <thead>
                <tr>
                  <th>Name</th>
                  <th>Created</th>
                  <th>Labels</th>
                  <th class="col-actions">
                    Actions
                  </th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="s in filteredSecrets"
                  :key="s.secretId"
                >
                  <th
                    scope="row"
                    data-label="Secret"
                    class="rowhead"
                  >
                    {{ s.name }}
                  </th>
                  <td
                    data-label="Created"
                    class="subtle"
                  >
                    {{ fmtDate(s.createdAt) }}
                  </td>
                  <td data-label="Labels">
                    <span class="subtle">—</span>
                  </td>
                  <td class="col-actions">
                    <div
                      class="qa"
                      role="toolbar"
                      aria-label="Resource actions"
                    >
                      <Tooltip>
                        <TooltipTrigger as-child>
                          <button
                            class="iconact"
                            aria-label="Inspect"
                          >
                            <FileJson :size="15" />
                          </button>
                        </TooltipTrigger>
                        <TooltipContent>Inspect</TooltipContent>
                      </Tooltip>
                      <Tooltip>
                        <TooltipTrigger as-child>
                          <button
                            class="iconact"
                            disabled
                            aria-label="Remove"
                          >
                            <Trash2 :size="15" />
                          </button>
                        </TooltipTrigger>
                        <TooltipContent>In use — removal blocked</TooltipContent>
                      </Tooltip>
                    </div>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </template>

      <!-- Images (placeholder) -->
      <template v-else>
        <EmptyState
          heading="Image inventory coming in v0.3."
          body="Image scanning, digest comparison, and policy badges will appear here."
        />
      </template>
    </div>
  </TooltipProvider>
</template>

<style scoped>
.resources {
  display: flex;
  flex-direction: column;
  gap: var(--space-5);
}

.page-head {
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

.tabs {
  display: flex;
  gap: var(--space-0-5);
  border-bottom: 1px solid var(--border-subtle);
}

.scroll-x {
  overflow-x: auto;
}

.tab {
  height: 36px;
  padding: 0 var(--space-3);
  display: flex;
  align-items: center;
  gap: var(--space-2);
  font-size: var(--text-sm);
  font-weight: var(--weight-medium);
  color: var(--fg-subtle);
  border-bottom: 2px solid transparent;
  margin-bottom: -1px;
  background: none;
  border-top: none;
  border-left: none;
  border-right: none;
  cursor: pointer;
  white-space: nowrap;
}

.tab:hover {
  color: var(--fg);
}

.tab.active {
  color: var(--fg);
  border-bottom-color: var(--primary);
}

.faint {
  color: var(--fg-faint);
}

.mono {
  font-family: var(--font-mono);
}

.subtle {
  color: var(--fg-subtle);
}

.filterbar {
  display: flex;
  align-items: center;
  gap: var(--space-3);
  flex-wrap: wrap;
  margin-top: calc(-1 * var(--space-5) + var(--space-3));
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

.tbl-wrap {
  overflow-x: auto;
}

.tbl {
  width: 100%;
  border-collapse: collapse;
  font-size: var(--text-sm);
}

.tbl th,
.tbl td {
  padding: var(--density-cell-padding-y) var(--space-4);
  text-align: left;
  border-bottom: 1px solid var(--border-subtle);
}

.tbl th {
  font-family: var(--font-cond);
  font-size: var(--text-nano);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  color: var(--fg-faint);
  font-weight: var(--weight-semibold);
  background: var(--surface-1);
}

.tbl tbody tr:last-child td,
.tbl tbody tr:last-child th {
  border-bottom: none;
}

.tbl tbody tr:hover {
  background: var(--surface-2);
}

.rowhead {
  font-weight: var(--weight-semibold);
  white-space: nowrap;
}

.tbl .col-actions {
  position: sticky;
  right: 0;
  background: var(--surface-1);
  width: 100px;
  text-align: left;
}

.tbl tbody tr:hover .col-actions {
  background: var(--surface-2);
}

.qa {
  display: flex;
  align-items: center;
  gap: var(--space-1);
}

.iconact {
  width: 30px;
  height: 30px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: var(--radius-md);
  border: 1px solid transparent;
  background: transparent;
  color: var(--fg-subtle);
  cursor: pointer;
}

.iconact:hover {
  background: var(--surface-3);
  color: var(--fg);
  border-color: var(--border-subtle);
}

.iconact:disabled {
  opacity: 0.4;
  pointer-events: none;
  cursor: not-allowed;
}

.res-note {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  padding: var(--density-cell-padding-y) var(--space-4);
  font-size: var(--text-caption);
  color: var(--fg-muted);
  background: var(--surface-1);
  border-bottom: 1px solid var(--border-subtle);
}

.label-chip {
  display: inline-flex;
  font-size: var(--text-micro);
  color: var(--fg-muted);
  background: var(--surface-3);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-xs);
  padding: 1px var(--space-1-5);
  margin-right: var(--space-1);
}

.res-path {
  font-size: var(--text-caption);
}
</style>
