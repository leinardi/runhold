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
import { ref, computed, watch, onBeforeUnmount, useTemplateRef, type ComponentPublicInstance } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useQuery, useQueryClient } from '@tanstack/vue-query'
import { Network, HardDrive, FileCog, KeyRound, Layers, FilterX, Check, Lock } from '@lucide/vue'
import { networkKeys, listNetworks, configKeys, listConfigs, secretKeys, listSecrets } from '@/api/swarmResources'
import { volumeKeys, listVolumes } from '@/api/volumes'
import { imageKeys, listImages } from '@/api/images'
import { checkImage } from '@/api/mutations'
import { useToast } from '@/composables/useToast'
import SearchInput from '@/components/SearchInput.vue'
import FilterBar from '@/components/FilterBar.vue'
import FilterChip from '@/components/FilterChip.vue'
import ResourceDrawer from '@/components/ResourceDrawer.vue'
import type { ResourceTarget } from '@/components/ResourceDrawer.vue'
import EmptyState from '@/components/EmptyState.vue'
import ImagesTable, { type CheckState } from '@/components/resources/ImagesTable.vue'
import ResourceTable from '@/components/resources/ResourceTable.vue'
import { useListRowFocus } from '@/composables/useListRowFocus'
import { useShortcutContext } from '@/composables/useShortcutContext'
import { useResourceFilters } from '@/composables/useResourceFilters'
import ConfirmDangerDialog from '@/components/ConfirmDangerDialog.vue'
import { useResourceRemoval } from '@/composables/useResourceRemoval'
import type { RemovalTarget, ResourceKind } from '@/composables/useResourceRemoval'
import { useSession } from '@/composables/useSession'
import { formatRelative } from '@/composables/useTimeFormat'
import { sortResourceRows, sortRows } from '@/lib/sortRows'
import type { SortDir } from '@/lib/sortRows'
import {
  CONFIGS,
  IMAGES,
  matchesSearch,
  NETWORKS,
  REMOVABLE_KINDS,
  SECRETS,
  VOLUMES,
  type RemovableKind,
  type RemovableRow,
  type ResTab,
  type ResourceKindBase,
  type SafeToRemove,
} from '@/pages/resources/kinds'

const { t } = useI18n()
const queryClient = useQueryClient()
const toast = useToast()
const { isAdmin } = useSession()
const removal = useResourceRemoval()

const RES_TABS: { id: ResTab; icon: typeof Network }[] = [
  { id: 'networks', icon: Network },
  { id: 'volumes', icon: HardDrive },
  { id: 'configs', icon: FileCog },
  { id: 'secrets', icon: KeyRound },
  { id: 'images', icon: Layers },
]

const route = useRoute()
const router = useRouter()

function tabFromRouteParam(value: unknown): ResTab {
  const raw = Array.isArray(value) ? value[0] : value
  return RES_TABS.some((tab) => tab.id === raw) ? raw as ResTab : 'networks'
}

const activeTab = ref<ResTab>(tabFromRouteParam(route.params['type']))
// The tab's own icon heads its empty state when nothing is filtered: a filter icon there would
// promise a Clear filters that has nothing to clear.
const activeTabIcon = computed(() => RES_TABS.find((tab) => tab.id === activeTab.value)?.icon ?? Layers)
// Command palette deep link (?q=) prefills the search box so a resource found in the palette lands
// pre-filtered on this page (command-search.md), and a later ?q= link re-scopes it.
// safe: the safe-to-remove filter. Hidden on Images, which has no consumer-safety answer — assess
// removability there from Used by and Policy instead (resources.md).
// failed: the check-failed filter, Images only: a failed check is the row an operator is looking
// for on a tab long enough that scanning the Failure column for one is not a plan.
const {
  searchQuery,
  facets: { safe: safeOnly, failed: failedOnly },
  hasFilters,
  clearFilters,
  syncSearchFromRoute,
} = useResourceFilters({
  facets: { safe: false, failed: false },
  searchRouteKey: 'q',
  followRoute: true,
  trimSearch: true,
})
const sortKey = ref<string | null>(null)
const sortDir = ref<SortDir>(null)

watch(
  () => route.params['type'],
  (value) => {
    activeTab.value = tabFromRouteParam(value)
    syncSearchFromRoute()
    safeOnly.value = false
    failedOnly.value = false
    sortKey.value = null
    sortDir.value = null
  },
)

function handleSort(key: string, dir: SortDir) {
  sortKey.value = dir ? key : null
  sortDir.value = dir
}

const expandedImageRefs = ref<Set<string>>(new Set())

function toggleImageExpand(ref: string) {
  const next = new Set(expandedImageRefs.value)
  if (next.has(ref)) { next.delete(ref) } else { next.add(ref) }
  expandedImageRefs.value = next
}

// Inspect and Show consumers are the same read-only pair on every tab, so they open one drawer in
// two modes rather than two unrelated surfaces.
const drawerTarget = ref<ResourceTarget | null>(null)
const drawerMode = ref<'consumers' | 'inspect'>('consumers')

function openResource(target: ResourceTarget, mode: 'consumers' | 'inspect') {
  drawerTarget.value = target
  drawerMode.value = mode
}

// A check reads the registry and changes nothing on any node, so it needs no confirmation and its
// progress belongs on the button rather than in a modal: idle -> checking -> done, and back to idle
// so it can be run again. states.md.
const checkStates = ref<Record<string, CheckState>>({})
const DONE_LINGER_MS = 2600
const doneTimers = new Map<string, ReturnType<typeof setTimeout>>()

onBeforeUnmount(() => {
  for (const timer of doneTimers.values()) clearTimeout(timer)
  doneTimers.clear()
})

function settleCheck(imageRef: string, ok: boolean) {
  if (!ok) {
    // A failed check returns to idle, not to a dead "failed" button: the reason is in the toast and
    // in the row's own Failure column, and the operator's next move is to try again.
    delete checkStates.value[imageRef]

    return
  }

  checkStates.value[imageRef] = 'done'
  doneTimers.set(imageRef, setTimeout(() => {
    delete checkStates.value[imageRef]
    doneTimers.delete(imageRef)
  }, DONE_LINGER_MS))
}

async function handleRecheckImage(imageRef: string) {
  if (checkStates.value[imageRef]) return

  checkStates.value[imageRef] = 'running'

  try {
    const results = await checkImage(imageRef)
    void queryClient.invalidateQueries({ queryKey: imageKeys.all })
    const failed = results.filter((r) => r.failureClass)
    if (failed.length > 0) {
      settleCheck(imageRef, false)
      toast.error(t('toast.images.recheckFailedFor', { ref: imageRef }), {
        description: t('toast.images.recheckFailedDetail', {
          reason: failed[0]?.failureDetail ?? failed[0]?.failureClass ?? '',
        }),
        actionLabel: t('toast.images.registrySettings'),
        actionTo: '/settings',
      })
    } else {
      settleCheck(imageRef, true)
      toast.success(t('toast.images.recheckDone', { count: results.length }))
    }
  } catch {
    settleCheck(imageRef, false)
    toast.error(t('toast.images.recheckError'), {
      actionLabel: t('toast.images.registrySettings'),
      actionTo: '/settings',
    })
  }
}

const { data: networksData } = useQuery({
  queryKey: networkKeys.list(),
  queryFn: ({ signal }) => listNetworks(signal),
})
const { data: volumesData } = useQuery({
  queryKey: volumeKeys.list(),
  queryFn: ({ signal }) => listVolumes({}, signal),
})
const { data: configsData } = useQuery({
  queryKey: configKeys.list(),
  queryFn: ({ signal }) => listConfigs(signal),
})
const { data: secretsData } = useQuery({
  queryKey: secretKeys.list(),
  queryFn: ({ signal }) => listSecrets(signal),
})
const { data: imagesData, isPending: imagesPending, isError: imagesError } = useQuery({
  queryKey: imageKeys.list(),
  queryFn: ({ signal }) => listImages(signal),
  enabled: computed(() => activeTab.value === 'images'),
})

const networks = computed(() => networksData.value?.items ?? [])
const volumes = computed(() => volumesData.value?.items ?? [])
const configs = computed(() => configsData.value?.items ?? [])
const secrets = computed(() => secretsData.value?.items ?? [])
const images = computed(() => imagesData.value?.items ?? [])

const tabCounts = computed(() => ({
  networks: networks.value.length,
  volumes: volumes.value.length,
  configs: configs.value.length,
  secrets: secrets.value.length,
  images: images.value.length,
}))

const failedCount = computed(() => images.value.filter((img) => !!img.failureClass).length)

const filteredImages = computed(() =>
  images.value.filter(
    (img) => (!failedOnly.value || !!img.failureClass) && matchesSearch(img, IMAGES.searchFields, ql.value),
  ),
)

// The release answer is nested, and the table sorts by comparing top-level values, so the status
// is lifted to one. Rows the API answered nothing about sort together under the empty string
// rather than pretending to a state.
const imageRows = computed(() =>
  filteredImages.value.map((img) => ({ ...img, releaseStatus: img.release?.status ?? '' })),
)

const ql = computed(() => searchQuery.value.trim().toLowerCase())

// The chip shows only resources nothing is using. `unknown` is deliberately excluded: it means the
// evidence needed to prove nothing is using the resource was missing, so including it would be the
// falsely-safe answer the consumer model exists to prevent.
function isSafe(row: { safeToRemove: SafeToRemove }): boolean {
  return row.safeToRemove === 'safe'
}

function bySafety<T extends { safeToRemove: SafeToRemove }>(rows: T[]): T[] {
  return safeOnly.value ? rows.filter(isSafe) : rows
}

// Live count on the chip reflects what turning it on would show, before the search filter — the
// prototype counts the whole tab, so the number does not move as the user types.
const safeCounts = computed(() => ({
  networks: networks.value.filter(isSafe).length,
  volumes: volumes.value.filter(isSafe).length,
  configs: configs.value.filter(isSafe).length,
  secrets: secrets.value.filter(isSafe).length,
}))



const filteredNetworks = computed(() =>
  bySafety(networks.value).filter((row) => matchesSearch(row, NETWORKS.searchFields, ql.value)),
)

const filteredVolumes = computed(() =>
  bySafety(volumes.value).filter((row) => matchesSearch(row, VOLUMES.searchFields, ql.value)),
)

const filteredConfigs = computed(() =>
  bySafety(configs.value).filter((row) => matchesSearch(row, CONFIGS.searchFields, ql.value)),
)

const filteredSecrets = computed(() =>
  bySafety(secrets.value).filter((row) => matchesSearch(row, SECRETS.searchFields, ql.value)),
)

const sortedNetworks = computed(() =>
  sortResourceRows(filteredNetworks.value, sortKey.value, sortDir.value),
)
const sortedVolumes = computed(() =>
  sortResourceRows(filteredVolumes.value, sortKey.value, sortDir.value),
)
const sortedConfigs = computed(() =>
  sortResourceRows(filteredConfigs.value, sortKey.value, sortDir.value),
)
const sortedSecrets = computed(() =>
  sortResourceRows(filteredSecrets.value, sortKey.value, sortDir.value),
)

const sortedImages = computed(() =>
  sortKey.value
    ? sortRows(imageRows.value, sortKey.value as keyof typeof imageRows.value[0], sortDir.value)
    : imageRows.value,
)

// Each tab's registry entry beside the rows the page already fetched, filtered and sorted for it.
// Read through getters so only the showing tab's rows are computed, as before.
interface TabRows<Row> {
  kind: Pick<ResourceKindBase<Row>, 'rowId' | 'supportsSafeFilter'>
  filtered: () => Row[]
  sorted: () => Row[]
}

interface RemovableTabRows extends TabRows<RemovableRow> {
  kind: Omit<RemovableKind<RemovableRow>, 'searchFields'>
}

const REMOVABLE_TAB_ROWS: Record<Exclude<ResTab, 'images'>, RemovableTabRows> = {
  networks: { kind: NETWORKS, filtered: () => filteredNetworks.value, sorted: () => sortedNetworks.value },
  volumes: { kind: VOLUMES, filtered: () => filteredVolumes.value, sorted: () => sortedVolumes.value },
  configs: { kind: CONFIGS, filtered: () => filteredConfigs.value, sorted: () => sortedConfigs.value },
  secrets: { kind: SECRETS, filtered: () => filteredSecrets.value, sorted: () => sortedSecrets.value },
}

const TAB_ROWS: Record<ResTab, TabRows<unknown>> = {
  ...REMOVABLE_TAB_ROWS,
  images: { kind: IMAGES, filtered: () => filteredImages.value, sorted: () => sortedImages.value },
}

const removableTab = computed(() => (activeTab.value === 'images' ? null : REMOVABLE_TAB_ROWS[activeTab.value]))

const supportsSafeFilter = computed(() => TAB_ROWS[activeTab.value].kind.supportsSafeFilter)

// j/k walk the rows of whichever tab is showing. Enter expands an image row — the only thing a
// resource row opens, since resources have no detail page of their own.
const currentRowIds = computed<string[]>(() => {
  const tab = TAB_ROWS[activeTab.value]

  return tab.sorted().map((row) => tab.kind.rowId(row))
})

const { focusedId, rowTabIndex } = useListRowFocus({
  rows: currentRowIds,
  // These rows were not focusable before, so the tables stay one tab stop apiece rather than adding
  // one per row to the console's densest surfaces.
  singleTabStop: true,
  open: (id) => {
    // Declined on every tab but Images, so Enter stays with the browser there instead of being
    // consumed by a handler with nothing to do.
    if (activeTab.value !== 'images') return false

    toggleImageExpand(id)
  },
})

// A tab switch replaces the rows entirely, so a focus carried across would point at a row from the
// table the operator has left.
watch(activeTab, () => { focusedId.value = null })

// `/` lands in this page's own filter rather than the command palette.
const searchRef = useTemplateRef<ComponentPublicInstance>('searchRef')
useShortcutContext().registerSearchInput(
  () => searchRef.value?.$el?.querySelector('input') ?? null,
)

const currentRows = computed(() => TAB_ROWS[activeTab.value].filtered().length)

const totalRows = computed(() => tabCounts.value[activeTab.value])

function changeTab(id: ResTab) {
  activeTab.value = id
  searchQuery.value = ''
  safeOnly.value = false
  failedOnly.value = false
  void router.push(`/resources/${id}`)
}

// The removal's blocking reason, phrased as the preflight will show it, or null when nothing
// blocks. Distinct from the tooltip: this one an operator reads with the resource's consumers in
// front of them.
function removalBlock(row: RemovableRow): string | null {
  if (!row.removalEligible) {
    return row.removalBlockedReason ?? t('resources.action.removeNotYetAvailable')
  }
  if (row.safeToRemove === 'in-use') return t('resources.removal.blocked.inUse')
  if (row.safeToRemove === 'unknown') {
    return row.unknownReason ?? t('resources.action.removeBlockedUnknown')
  }

  return null
}

function openRemoval(target: RemovalTarget): void {
  removal.open(target)
}

// The noun a removal target's kind reads as, from that kind's registry entry.
function kindNoun(kind: ResourceKind): string {
  return REMOVABLE_KINDS[kind].kindNoun(t)
}

// The dialog's own copy needs a resource-kind noun; the rest of its content is per-row.
const removalTitle = computed(() => {
  const target = removal.target.value
  if (!target) return ''

  return t('resources.removal.title', { kind: kindNoun(target.kind) })
})

const removalDescription = computed(() => {
  const target = removal.target.value
  if (!target) return ''

  return t('resources.removal.description', {
    kind: kindNoun(target.kind),
    name: target.name,
  })
})

// "What will happen" is written from the resource's own facts rather than a fixed script, because
// the honest answer differs: a node-scoped removal names its node, and an overridden protect label
// is worth restating at the moment of confirmation.
const removalConsequences = computed(() => {
  const target = removal.target.value
  if (!target) return []

  const items: Array<{ kind: 'info' | 'warning' | 'destructive'; text: string }> = [
    {
      kind: 'destructive',
      text: t('resources.removal.happens.removed', {
        kind: kindNoun(target.kind),
        name: target.name,
      }),
    },
  ]

  if (target.kind === 'volume') {
    items.push({ kind: 'destructive', text: t('resources.removal.happens.volumeData') })
  }

  items.push({ kind: 'info', text: t('resources.removal.happens.audited') })

  return items
})
</script>

<template>
  <div class="resources">
    <div class="page-head">
      <div>
        <h1>{{ t('resources.page.heading') }}</h1>
        <p class="sub">
          {{ t('resources.page.sub') }}
        </p>
      </div>
    </div>

    <!-- Tab bar -->
    <div class="resources__tabs">
      <div class="tabs">
        <button
          v-for="tab in RES_TABS"
          :key="tab.id"
          class="tab"
          :class="{ active: activeTab === tab.id }"
          @click="changeTab(tab.id)"
        >
          <component
            :is="tab.icon"
            :size="15"
            :stroke-width="1.75"
          />
          <!-- eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys -->
          {{ t(`resources.page.tabs.${tab.id}`) }}
          <span
            class="faint mono"
          >{{ tabCounts[tab.id] }}</span>
        </button>
      </div>
    </div>

    <FilterBar
      :label="t('resources.page.filterAriaLabel', { tab: activeTab })"
      :shown="currentRows"
      :total="totalRows"
      :dirty="hasFilters"
      @clear="clearFilters"
    >
      <SearchInput
        ref="searchRef"
        v-model="searchQuery"
        :placeholder="t('resources.page.searchPlaceholder', { tab: activeTab })"
        variant="filter"
        :max-width="240"
      />
      <!-- Both chips are role 4: an independent boolean narrowing, not one value out of many. Each
           belongs to the tabs that can answer it — Images has no consumer-safety verdict, and only
           Images records a failed check. -->
      <FilterChip
        v-if="supportsSafeFilter"
        :active="safeOnly"
        :count="safeCounts[activeTab as keyof typeof safeCounts]"
        @click="safeOnly = !safeOnly"
      >
        <Check :size="13" />
        {{ t('resources.safety.filterChip') }}
      </FilterChip>
      <FilterChip
        v-if="activeTab === 'images'"
        :active="failedOnly"
        :count="failedCount"
        @click="failedOnly = !failedOnly"
      >
        <Lock :size="13" />
        {{ t('resources.images.checkFailedChip') }}
      </FilterChip>
    </FilterBar>

    <!-- Networks, volumes, configs and secrets: one table per kind, drawn from its registry entry.
         Keyed by tab so a tab switch mounts a fresh table rather than patching one kind's rows into
         another's. -->
    <template v-if="removableTab">
      <EmptyState
        v-if="!removableTab.filtered().length"
        :key="`${activeTab}-empty`"
        :heading="removableTab.kind.emptyHeading(t, hasFilters)"
        :cta-label="hasFilters ? t('resources.empty.clearFilters') : undefined"
        @cta="clearFilters"
      >
        <template #icon>
          <FilterX
            v-if="hasFilters"
            :size="20"
          />
          <component
            :is="activeTabIcon"
            v-else
            :size="20"
          />
        </template>
      </EmptyState>
      <ResourceTable
        v-else
        :key="activeTab"
        :kind="removableTab.kind"
        :rows="removableTab.sorted()"
        :sort-key="sortKey"
        :sort-dir="sortDir"
        :row-tab-index="rowTabIndex"
        @sort="handleSort"
        @open="(row, mode) => openResource(removableTab!.kind.drawerTarget(row), mode)"
        @remove="(row) => openRemoval(removableTab!.kind.removalTarget(row, removalBlock(row)))"
      />
    </template>

    <!-- Images -->
    <template v-else>
      <div v-if="imagesPending || imagesError" />
      <div v-else-if="filteredImages.length === 0 && hasFilters">
        <EmptyState
          :heading="t('resources.empty.noMatch')"
          :cta-label="t('resources.empty.clearFilters')"
          @cta="clearFilters"
        >
          <template #icon>
            <FilterX :size="20" />
          </template>
        </EmptyState>
      </div>
      <div v-else-if="images.length === 0">
        <EmptyState
          :heading="t('resources.empty.images.heading')"
          :body="t('resources.empty.images.body')"
        >
          <template #icon>
            <Layers :size="20" />
          </template>
        </EmptyState>
      </div>
      <ImagesTable
        v-else
        :rows="sortedImages"
        :sort-key="sortKey"
        :sort-dir="sortDir"
        :row-tab-index="rowTabIndex"
        :expanded="expandedImageRefs"
        :check-states="checkStates"
        @sort="handleSort"
        @toggle-expand="toggleImageExpand"
        @recheck="handleRecheckImage"
        @open="openResource"
      />
    </template>
  </div>
  <ConfirmDangerDialog
    v-if="removal.target.value"
    :open="removal.isOpen.value"
    :title="removalTitle"
    :description="removalDescription"
    :confirm-label="t('resources.removal.confirm')"
    :protected="removal.target.value.protectedByLabel"
    :blocked-reason="removal.target.value.blockedReason"
    :used-by="removal.target.value.usedBy.map((c) => ({ id: c.id, label: c.name || c.id }))"
    :last-seen-used="removal.target.value.lastSeenUsedAt
      ? {
        timestamp: removal.target.value.lastSeenUsedAt,
        relative: formatRelative(removal.target.value.lastSeenUsedAt),
      }
      : null"
    :what-will-happen="removalConsequences"
    :scope="removal.target.value.scope"
    :scope-node="removal.target.value.nodeName ?? undefined"
    may-be-recreated
    :opt-in-label="removal.target.value.protectedByLabel && isAdmin
      ? t('dialogs.confirm.removal.overrideLabel')
      : undefined"
    :opt-in-description="removal.target.value.protectedByLabel && isAdmin
      ? t('dialogs.confirm.removal.overrideDescription')
      : undefined"
    @confirm="removal.confirm"
    @cancel="removal.close"
  />
  <ResourceDrawer
    :target="drawerTarget"
    :mode="drawerMode"
    @close="drawerTarget = null"
  />
</template>

<style scoped>
.resources {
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

.resources__tabs {
  margin-bottom: var(--space-3-5);
  overflow-x: auto;
  -webkit-overflow-scrolling: touch;
}

.resources__tabs > .tabs {
  min-width: max-content;
}

.tab .mono {
  margin-left: var(--space-0-5);
}

.faint {
  color: var(--fg-faint);
}

.mono {
  font-family: var(--font-mono);
}

.filterbar {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  flex-wrap: wrap;
  margin-bottom: var(--space-3-5);
}

.fb-count {
  font-size: var(--text-caption);
  color: var(--fg-faint);
  margin-left: auto;
}</style>
