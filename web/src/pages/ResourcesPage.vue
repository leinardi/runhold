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
import { Layers, FilterX, Check, Lock } from '@lucide/vue'
import { networkKeys, listNetworks, configKeys, listConfigs, secretKeys, listSecrets } from '@/api/swarmResources'
import { volumeKeys, listVolumes } from '@/api/volumes'
import { imageKeys, listImages } from '@/api/images'
import { checkImage } from '@/api/mutations'
import { useToast } from '@/composables/useToast'
import SearchInput from '@/components/SearchInput.vue'
import FilterBar from '@/components/FilterBar.vue'
import FilterChip from '@/components/FilterChip.vue'
import { openRuntimePanel } from '@/composables/useRuntimePanel'
import type { ResourceTab, ResourceTarget } from '@/lib/runtimePanelTarget'
import EmptyState from '@/components/EmptyState.vue'
import ImagesTable, { type CheckState } from '@/components/resources/ImagesTable.vue'
import ResourceTable from '@/components/resources/ResourceTable.vue'
import { useListRowFocus } from '@/composables/useListRowFocus'
import { useShortcutContext } from '@/composables/useShortcutContext'
import { useResourceFilters } from '@/composables/useResourceFilters'
import { oneOf, useQueryParam } from '@/composables/useQueryParam'
import ResourceRemovalDialog from '@/components/resources/ResourceRemovalDialog.vue'
import PageHead from '@/components/PageHead.vue'
import { useResourceRemoval } from '@/composables/useResourceRemoval'
import type { RemovalTarget, ResourceKind } from '@/composables/useResourceRemoval'
import { useSession } from '@/composables/useSession'
import { useDeepLinkActions } from '@/composables/useDeepLinkActions'
import CheckAllImagesDialog from '@/components/resources/CheckAllImagesDialog.vue'
import { matchesPolicySource } from '@/lib/policySource'
import { sortResourceRows } from '@/lib/sortRows'
import type { SortDir } from '@/lib/sortRows'
import { controllerText } from '@/lib/controllerText'
import { midSentence } from '@/lib/midSentence'
import { withAside } from '@/lib/punctuation'
import { failureClassLabel } from '@/lib/registryFailure'
import {
  CONFIGS,
  IMAGES,
  matchesSearch,
  NETWORKS,
  REMOVABLE_KINDS,
  RESOURCE_SORT_KEYS,
  SECRETS,
  tabChipParsers,
  tabFromRouteParam,
  VOLUMES,
  type RemovableKind,
  type RemovableRow,
  type ResTab,
  type ResourceKindBase,
  type SafeToRemove,
} from '@/pages/resources/kinds'
import { RES_TAB_ICONS } from '@/pages/resources/tabIcons'
import ResourceTabs from '@/components/resources/ResourceTabs.vue'

const { t } = useI18n()
const queryClient = useQueryClient()
const toast = useToast()
const { isAdmin, isSessionPending } = useSession()
const removal = useResourceRemoval()

const route = useRoute()
const router = useRouter()

const activeTab = ref<ResTab>(tabFromRouteParam(route.params['type']))
// The tab's own icon heads its empty state when nothing is filtered: a filter icon there would
// promise a Clear filters that has nothing to clear.
const activeTabIcon = computed(() => RES_TAB_ICONS[activeTab.value])
// eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys -- keys are the ResTab union
const activeTabName = computed(() => midSentence(t(`resources.page.tabs.${activeTab.value}`)))
// The search box is kept under ?q=, which is also the command palette's deep link: a resource found
// in the palette lands pre-filtered on this page (command-search.md), and a later ?q= link
// re-scopes it.
// safe: the safe-to-remove filter. Hidden on Images, which has no consumer-safety answer — assess
// removability there from Used by and Policy instead (resources.md).
// failed: the check-failed filter, Images only: a failed check is the row an operator is looking
// for on a tab long enough that scanning the Failure column for one is not a plan.
const chipParsers = tabChipParsers(() => tabFromRouteParam(route.params['type']))
const {
  searchQuery,
  facets: { safe: safeOnly, failed: failedOnly },
  hasFilters,
  clearFilters,
} = useResourceFilters({ facets: { safe: false, failed: false }, parsers: chipParsers, trimSearch: true })

// The column sort, kept as two keys. Either half missing, or a key the showing tab has no column
// for, leaves the table unsorted rather than half-applied.
// A key no tab sorts by is dropped from the URL (QA-155); one another tab has is reset with the tab.
const sortParam = useQueryParam('sort', '', { parse: oneOf([...new Set(Object.values(RESOURCE_SORT_KEYS).flat())]) })
const dirParam = useQueryParam('dir', '', { parse: oneOf(['asc', 'desc']) })
const sortKey = computed(() =>
  dirParam.value && RESOURCE_SORT_KEYS[activeTab.value].includes(sortParam.value) ? sortParam.value : null,
)
const sortDir = computed<SortDir>(() => (sortKey.value ? dirParam.value as SortDir : null))

// Only the tab follows the path: arriving on a new tab path reconciles every query key to what the
// link names (router/listQuery.ts), which resets the search, the chips and the sort. A path naming
// no tab is replaced by the tab shown, so a mistyped or stale link is not passed on as it was.
watch(() => route.params['type'], (value) => {
  activeTab.value = tabFromRouteParam(value)
  if (value && value !== activeTab.value) void router.replace({ path: `/resources/${activeTab.value}`, query: route.query })
}, { immediate: true })

function handleSort(key: string, dir: SortDir) {
  sortParam.value = dir ? key : ''
  dirParam.value = dir ?? ''
}

const expandedImageRefs = ref<Set<string>>(new Set())

function toggleImageExpand(ref: string) {
  const next = new Set(expandedImageRefs.value)
  if (next.has(ref)) { next.delete(ref) } else { next.add(ref) }
  expandedImageRefs.value = next
}

// Inspect and Show consumers are the same read-only pair on every tab, so they open the one runtime
// panel in two modes rather than two unrelated surfaces.
function openResource(target: ResourceTarget, mode: ResourceTab) {
  openRuntimePanel({ kind: 'resource', resourceKind: target.kind, resource: target, tab: mode })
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

// The palette's Re-check all images lands here (Q-3); the sweep is the admin's, as its route is.
const checkAllOpen = ref(false)
useDeepLinkActions().watchConfirmAction(['check-all'], () => !isSessionPending.value, () => {
  checkAllOpen.value = isAdmin.value
})

async function handleRecheckImage(imageRef: string) {
  if (checkStates.value[imageRef]) return

  checkStates.value[imageRef] = 'running'

  try {
    const results = await checkImage(imageRef)
    void queryClient.invalidateQueries({ queryKey: imageKeys.all })
    const failure = results.find((r) => r.failureClass)
    if (failure?.failureClass) {
      settleCheck(imageRef, false)
      const { text, original } = controllerText(failure.failureDetail, failureClassLabel(t, failure.failureClass))
      toast.error(t('toast.images.recheckFailedFor', { ref: imageRef }), {
        // A toast has no hover, so the registry's own words follow the translated ones.
        description: t('toast.images.recheckFailedDetail', { reason: original ? withAside(text, original) : text }),
        actionLabel: t('toast.images.registrySettings'),
        actionTo: isAdmin.value ? '/settings?section=registries' : undefined,
      })
    } else {
      settleCheck(imageRef, true)
      toast.success(t('toast.images.recheckDone', { count: results.length }, results.length))
    }
  } catch {
    settleCheck(imageRef, false)
    toast.error(t('toast.images.recheckError'), {
      actionLabel: t('toast.images.registrySettings'),
      actionTo: isAdmin.value ? '/settings?section=registries' : undefined,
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
    (img) => (!failedOnly.value || !!img.failureClass)
      && (matchesSearch(img, IMAGES.searchFields, ql.value) || matchesPolicySource(t, img.policySource, ql.value)),
  ),
)

// The table sorts by comparing top-level values, so the nested release status is lifted to one.
// Rows the API answered nothing about sort together under the empty status rather than pretending
// to a state. Used by sorts on the consumer list's length, as on every other tab.
const imageRows = computed(() =>
  filteredImages.value.map((img) => ({ ...img, releaseStatus: img.release?.status ?? '' })),
)

const ql = computed(() => searchQuery.value.trim().toLowerCase())

// The chip shows only resources nothing is using and Runhold may remove. `unknown` would be the
// falsely-safe answer the consumer model exists to prevent; an object the server will not remove
// (`host` is unused, and still not a candidate) is no candidate either.
function isSafe(row: { safeToRemove: SafeToRemove; removalEligible: boolean }): boolean {
  return row.removalEligible && row.safeToRemove === 'safe'
}

function bySafety<T extends { safeToRemove: SafeToRemove; removalEligible: boolean }>(rows: T[]): T[] {
  return safeOnly.value ? rows.filter(isSafe) : rows
}

// Live count on the chip reflects what turning it on would show, before the search filter:
// it counts the whole tab, so the number does not move as the user types.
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

const sortedImages = computed(() => sortResourceRows(imageRows.value, sortKey.value, sortDir.value))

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
  // Declined, and left out of the ? overlay, on every tab but Images: Enter stays with the browser.
  openLabel: () => (activeTab.value === 'images' ? 'expand' : null),
  open: (id) => {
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
</script>

<template>
  <div class="resources">
    <PageHead
      :heading="t('resources.page.heading')"
      :sub="t('resources.page.sub')"
    />

    <ResourceTabs
      :active="activeTab"
      :counts="tabCounts"
      @change="changeTab"
    />

    <FilterBar
      :label="t('resources.page.filterAriaLabel', { tab: activeTabName })"
      :shown="currentRows"
      :total="totalRows"
      :dirty="hasFilters"
      @clear="clearFilters"
    >
      <SearchInput
        ref="searchRef"
        v-model="searchQuery"
        :placeholder="t('resources.page.searchPlaceholder', { tab: activeTabName })"
        variant="filter"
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
        v-if="activeTab === 'images' && (failedCount > 0 || failedOnly)"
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
  <ResourceRemovalDialog
    :open="removal.isOpen.value"
    :target="removal.target.value"
    :kind-noun="removal.target.value ? kindNoun(removal.target.value.kind) : ''"
    :can-override="isAdmin"
    @confirm="removal.confirm"
    @cancel="removal.close"
  />
  <CheckAllImagesDialog
    :open="checkAllOpen"
    @close="checkAllOpen = false"
  />
</template>

<style scoped>
.resources {
  display: flex;
  flex-direction: column;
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
