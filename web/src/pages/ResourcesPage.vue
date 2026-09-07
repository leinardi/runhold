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
import { Network, HardDrive, FileCog, KeyRound, Layers, FileJson, Trash2, Eye, EyeOff, FilterX, RefreshCw, Loader, Check, Lock, Share2, Shield } from '@lucide/vue'
import { networkKeys, listNetworks, configKeys, listConfigs, secretKeys, listSecrets } from '@/api/swarmResources'
import { volumeKeys, listVolumes } from '@/api/volumes'
import { imageKeys, listImages, type Image } from '@/api/images'
import { checkImage } from '@/api/mutations'
import { useToast } from '@/composables/useToast'
import UpdateBadge from '@/components/UpdateBadge.vue'
import SearchInput from '@/components/SearchInput.vue'
import FilterBar from '@/components/FilterBar.vue'
import FilterChip from '@/components/FilterChip.vue'
import SafeToRemoveCell from '@/components/SafeToRemoveCell.vue'
import ResourceDrawer from '@/components/ResourceDrawer.vue'
import type { ResourceTarget } from '@/components/ResourceDrawer.vue'
import BlockedBtn from '@/components/BlockedBtn.vue'
import EmptyState from '@/components/EmptyState.vue'
import SortTh from '@/components/SortTh.vue'
import TableScrollWrap from '@/components/TableScrollWrap.vue'
import { useListRowFocus, SHORTCUT_ROW_ATTR } from '@/composables/useListRowFocus'
import { useShortcutContext } from '@/composables/useShortcutContext'
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip'
import type { components } from '@/api/types.gen'
import ConfirmDangerDialog from '@/components/ConfirmDangerDialog.vue'
import { useResourceRemoval } from '@/composables/useResourceRemoval'
import type { RemovalTarget, ResourceKind } from '@/composables/useResourceRemoval'
import { useSession } from '@/composables/useSession'
import { formatRelative } from '@/composables/useTimeFormat'
import { sortRows } from '@/lib/sortRows'
import type { SortDir } from '@/lib/sortRows'
import { formatBytes } from '@/lib/pruneFormat'
import { releaseStatusLabelKey } from '@/lib/releaseStatus'

const { t } = useI18n()
const queryClient = useQueryClient()
const toast = useToast()
const { isAdmin } = useSession()
const removal = useResourceRemoval()

type ResTab = 'networks' | 'volumes' | 'configs' | 'secrets' | 'images'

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

// Command palette deep link (?q=) prefills the search box so a resource found
// in the palette lands pre-filtered on this page (command-search.md).
function searchQueryFromRoute(): string {
  const raw = route.query?.['q']
  return typeof raw === 'string' ? raw : ''
}

const activeTab = ref<ResTab>(tabFromRouteParam(route.params['type']))
const searchQuery = ref(searchQueryFromRoute())
// Safe-to-remove filter. Hidden on Images, which has no consumer-safety answer — assess
// removability there from Used by and Policy instead (resources.md).
const safeOnly = ref(false)
// Check-failed filter, Images only: a failed check is the row an operator is looking for on a tab
// long enough that scanning the Failure column for one is not a plan.
const failedOnly = ref(false)
const sortKey = ref<string | null>(null)
const sortDir = ref<SortDir>(null)

watch(
  () => route.params['type'],
  (value) => {
    activeTab.value = tabFromRouteParam(value)
    searchQuery.value = searchQueryFromRoute()
    safeOnly.value = false
    failedOnly.value = false
    sortKey.value = null
    sortDir.value = null
  },
)

watch(
  () => route.query?.['q'],
  () => {
    searchQuery.value = searchQueryFromRoute()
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

// An image's consumers are recorded as ids, which is all /api/images carries — no safety verdict
// either, because an image is never removed from this view. The drawer shows what is known rather
// than inventing names for it.
function imageTarget(img: Image): ResourceTarget {
  return {
    kind: 'image',
    id: img.imageRef,
    name: img.imageRef,
    subline: img.registry,
    consumers: [
      ...(img.usedByServices ?? []).map((id) => ({ type: 'service' as const, id, name: id })),
      ...(img.usedByContainers ?? []).map((id) => ({ type: 'container' as const, id, name: id })),
    ],
  }
}

// A check reads the registry and changes nothing on any node, so it needs no confirmation and its
// progress belongs on the button rather than in a modal: idle -> checking -> done, and back to idle
// so it can be run again. states.md.
type CheckState = 'running' | 'done'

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

// The evidence behind the Update verdict. Same-as-running is deliberately quiet; a differing digest
// carries the warn tone the forensics vocabulary uses; and no answer at all — the policy skipped the
// check, or it failed — reads as absent, never as "same".
function remoteDigestCell(img: Image): { text: string, cls: string, title: string } {
  if (!img.remoteDigest) {
    return {
      text: '—',
      cls: 'dg none',
      title: img.failureDetail
        ? t('resources.images.remoteNoneTitle', { reason: img.failureDetail })
        : t('resources.images.remoteNotResolved'),
    }
  }

  const differs = img.remoteDigest !== img.runningDigest

  return {
    text: differs ? img.remoteDigest.slice(0, 19) : t('resources.images.remoteSame'),
    cls: differs ? 'dg diff' : 'dg',
    title: differs
      ? t('resources.images.remoteDiffTitle')
      : t('resources.images.remoteSameTitle'),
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
    (img) =>
      (!failedOnly.value || !!img.failureClass) &&
      (!ql.value ||
        img.imageRef.toLowerCase().includes(ql.value) ||
        (img.updateState ?? '').toLowerCase().includes(ql.value) ||
        (img.policySource ?? '').toLowerCase().includes(ql.value)),
  ),
)

// The release answer is nested, and the table sorts by comparing top-level values, so the status
// is lifted to one. Rows the API answered nothing about sort together under the empty string
// rather than pretending to a state.
const imageRows = computed(() =>
  filteredImages.value.map((img) => ({ ...img, releaseStatus: img.release?.status ?? '' })),
)

// The label for a release state, from the same message group every other release surface reads.
// An unknown status is shown verbatim: this build can be older than the controller that sent it.
function releaseLabel(status: string): string {
  const key = releaseStatusLabelKey(status)

  // eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys
  return key ? t(key) : status
}

// Violet for the states that name a newer version, neutral for the ones that explain why there is
// none: the --release family is release *awareness*, and "detection is off" is not that.
const RELEASE_AVAILABLE_STATES = new Set([
  'patch-available',
  'minor-available',
  'major-available',
])

function releasePillClass(status: string): string {
  return RELEASE_AVAILABLE_STATES.has(status) ? 'pill release' : 'pill neutral'
}

const ql = computed(() => searchQuery.value.trim().toLowerCase())

type SafeToRemove = components['schemas']['SafeToRemove']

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

const supportsSafeFilter = computed(() => activeTab.value !== 'images')

const filteredNetworks = computed(() =>
  bySafety(networks.value).filter(
    (n) =>
      !ql.value ||
      n.name.toLowerCase().includes(ql.value) ||
      n.driver.toLowerCase().includes(ql.value) ||
      n.scope.toLowerCase().includes(ql.value),
  ),
)

const filteredVolumes = computed(() =>
  bySafety(volumes.value).filter(
    (v) =>
      !ql.value ||
      v.volumeName.toLowerCase().includes(ql.value) ||
      v.driver.toLowerCase().includes(ql.value),
  ),
)

const filteredConfigs = computed(() =>
  bySafety(configs.value).filter((c) => !ql.value || c.name.toLowerCase().includes(ql.value)),
)

const filteredSecrets = computed(() =>
  bySafety(secrets.value).filter((s) => !ql.value || s.name.toLowerCase().includes(ql.value)),
)

// "Used by" is a count, and sortRows compares stringified values — String([]) and
// String([{…}]) are both useless for ordering. Sort that one column on the array length instead,
// so the canonical numeric SortTh behaves as the prototype specifies.
function sortResourceRows<T extends { usedBy: unknown[] }>(
  rows: T[],
  key: string | null,
  dir: SortDir,
): T[] {
  if (!key || !dir) return rows
  if (key === 'usedBy') {
    const factor = dir === 'asc' ? 1 : -1
    return [...rows].sort((a, b) => (a.usedBy.length - b.usedBy.length) * factor)
  }
  return sortRows(rows, key as keyof T, dir)
}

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

// j/k walk the rows of whichever tab is showing. Enter expands an image row — the only thing a
// resource row opens, since resources have no detail page of their own.
// fallow-ignore-next-line complexity
const currentRowIds = computed<string[]>(() => {
  switch (activeTab.value) {
    case 'networks': return sortedNetworks.value.map((row) => row.networkId)
    case 'volumes': return sortedVolumes.value.map((row) => row.volumeName)
    case 'configs': return sortedConfigs.value.map((row) => row.configId)
    case 'secrets': return sortedSecrets.value.map((row) => row.secretId)
    case 'images': return sortedImages.value.map((row) => row.imageRef)
    default: return []
  }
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

// fallow-ignore-next-line complexity
const currentRows = computed(() => {
  switch (activeTab.value) {
    case 'networks': return filteredNetworks.value.length
    case 'volumes': return filteredVolumes.value.length
    case 'configs': return filteredConfigs.value.length
    case 'secrets': return filteredSecrets.value.length
    case 'images': return filteredImages.value.length
    default: return 0
  }
})

const totalRows = computed(() => tabCounts.value[activeTab.value])

function changeTab(id: ResTab) {
  activeTab.value = id
  searchQuery.value = ''
  safeOnly.value = false
  failedOnly.value = false
  void router.push(`/resources/${id}`)
}

function clearFilters() {
  searchQuery.value = ''
  safeOnly.value = false
  failedOnly.value = false
}

const hasFilters = computed(() => searchQuery.value !== '' || safeOnly.value || failedOnly.value)

// The Used by count is only meaningful when the evidence behind it was complete. Under `unknown`
// the list may be missing entries, so a bare "0" beside an "Unknown" verdict would read as a
// settled answer; show an em dash instead and let the popover carry the detail.
function usedByLabel(row: { usedBy: unknown[]; safeToRemove: SafeToRemove }): string {
  return row.safeToRemove === 'unknown' ? '—' : String(row.usedBy.length)
}

// How many consumer names the Remove tooltip spells out before summarising the rest.
const NAMED_CONSUMERS = 3

// Why the Remove button is disabled, most specific reason first. The resource-level reason is the
// useful answer: an operator who sees "in use" learns something a generic message would hide. The
// protect label is deliberately absent — a protected resource still offers the action, and the
// preflight explains what overriding it would mean.
function removeBlockedReason(row: {
  safeToRemove: SafeToRemove
  usedBy: { id: string; name: string }[]
  unknownReason?: string | null
  removalEligible: boolean
  removalBlockedReason?: string | null
}): string {
  // Role first: a viewer cannot remove anything, whatever the resource's own state says.
  if (!isAdmin.value) return t('resources.action.removeAdminOnly')

  if (!row.removalEligible) {
    return row.removalBlockedReason ?? t('resources.action.removeNotYetAvailable')
  }
  if (row.safeToRemove === 'in-use') {
    const names = row.usedBy.map((consumer) => consumer.name || consumer.id)
    if (names.length) {
      const shown = names.slice(0, NAMED_CONSUMERS).join(', ')
      const rest = names.length - NAMED_CONSUMERS
      return t('resources.action.removeBlockedInUseNamed', {
        names: rest > 0 ? t('resources.consumers.andMore', { names: shown, count: rest }) : shown,
      })
    }
    return t('resources.action.removeBlockedInUse')
  }
  if (row.safeToRemove === 'unknown') return t('resources.action.removeBlockedUnknown')
  return t('resources.action.removeNotYetAvailable')
}

// The protect label as the API returns it: raw label JSON on networks, configs and secrets, and a
// computed flag on volumes (where it is part of the reclaim verdict).
function isProtectedByLabel(labels: Record<string, string> | null | undefined): boolean {
  return labels?.['runhold.prune.protect'] === 'true'
}

// Who gets the Remove button at all. Only an admin: every removal endpoint is admin-only, so
// offering a viewer a destructive button that ends in a 403 after a full preflight is worse than
// telling them up front why it is unavailable.
//
// Safety and the protect label are deliberately not part of this. Both block *inside* the
// preflight, where the operator can read the consumers or the server's own reason — which is what
// the canonical preflight is for. Hiding the action would leave them with the answer "no" and no
// way to learn why.
function canAttemptRemoval(): boolean {
  return isAdmin.value
}

// The removal's blocking reason, phrased as the preflight will show it, or null when nothing
// blocks. Distinct from the tooltip: this one an operator reads with the resource's consumers in
// front of them.
function removalBlock(row: {
  safeToRemove: SafeToRemove
  usedBy: { id: string; name: string }[]
  unknownReason?: string | null
  removalEligible: boolean
  removalBlockedReason?: string | null
}): string | null {
  if (!row.removalEligible) {
    return row.removalBlockedReason ?? t('resources.action.removeNotYetAvailable')
  }
  if (row.safeToRemove === 'in-use') return t('resources.removal.blocked.inUse')
  if (row.safeToRemove === 'unknown') {
    return row.unknownReason ?? t('resources.action.removeBlockedUnknown')
  }

  return null
}

// What the preflight will say the removal affects. Swarm-scoped objects — overlay networks,
// configs and secrets — are gone everywhere at once; a local network or a volume is gone on one
// node, and another node may hold a different resource of the same name.
function removalScope(kind: ResourceKind, dockerScope?: string): 'cluster' | 'node' {
  if (kind === 'config' || kind === 'secret') return 'cluster'
  if (kind === 'network') return dockerScope === 'swarm' ? 'cluster' : 'node'

  return 'node'
}

function openRemoval(target: RemovalTarget): void {
  removal.open(target)
}

// Literal keys rather than an interpolated one: the i18n linter can only verify keys it can see,
// and a dynamic key is exactly how a translation goes missing unnoticed.
function kindNoun(kind: ResourceKind): string {
  switch (kind) {
    case 'network':
      return t('resources.removal.kind.network')
    case 'volume':
      return t('resources.removal.kind.volume')
    case 'config':
      return t('resources.removal.kind.config')
    case 'secret':
      return t('resources.removal.kind.secret')
  }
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

function fmtDate(dateStr: string | null | undefined): string {
  if (!dateStr) return '—'
  return new Date(dateStr).toLocaleDateString()
}

// Accepts null as well as undefined: the API emits `labels: null` for a resource that has none,
// which the schema now declares nullable.
function fmtLabels(labels: Record<string, string> | null | undefined): string[] {
  if (!labels) return []
  return Object.entries(labels).map(([k, v]) => `${k}=${v}`)
}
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

    <!-- Networks -->
    <template v-if="activeTab === 'networks'">
      <EmptyState
        v-if="!filteredNetworks.length"
        :heading="t('resources.empty.networks')"
        :cta-label="t('resources.empty.clearFilters')"
        @cta="clearFilters"
      >
        <template #icon>
          <FilterX :size="20" />
        </template>
      </EmptyState>
      <div
        v-else
        class="card resource-table-card"
      >
        <TableScrollWrap>
          <table class="tbl flip">
            <thead>
              <tr>
                <SortTh
                  sort-key="name"
                  :active-key="sortKey"
                  :dir="sortDir"
                  @sort="handleSort"
                >
                  {{ t('resources.table.networks.name') }}
                </SortTh>
                <SortTh
                  sort-key="driver"
                  :active-key="sortKey"
                  :dir="sortDir"
                  @sort="handleSort"
                >
                  {{ t('resources.table.networks.driver') }}
                </SortTh>
                <th>{{ t('resources.table.networks.scope') }}</th>
                <th>{{ t('resources.table.networks.attachable') }}</th>
                <th>{{ t('resources.table.networks.internal') }}</th>
                <SortTh
                  sort-key="usedBy"
                  :active-key="sortKey"
                  :dir="sortDir"
                  numeric
                  @sort="handleSort"
                >
                  {{ t('resources.table.networks.usedBy') }}
                </SortTh>
                <th>{{ t('resources.table.networks.safeToRemove') }}</th>
                <th class="col-actions">
                  {{ t('resources.table.networks.actions') }}
                </th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="n in sortedNetworks"
                :key="n.networkId"
                v-bind="{ [SHORTCUT_ROW_ATTR]: n.networkId }"
                :tabindex="rowTabIndex(n.networkId)"
              >
                <th
                  scope="row"
                  class="rowhead"
                >
                  {{ n.name }}
                </th>
                <td
                  :data-label="t('resources.table.networks.driver')"
                  class="subtle"
                >
                  {{ n.driver }}
                </td>
                <td
                  :data-label="t('resources.table.networks.scope')"
                  class="subtle"
                >
                  {{ n.scope }}
                </td>
                <td :data-label="t('resources.table.networks.attachable')">
                  <span class="subtle">{{ n.attachable ? t('common.yes') : t('common.no') }}</span>
                </td>
                <td :data-label="t('resources.table.networks.internal')">
                  <span class="subtle">{{ n.internal ? t('common.yes') : t('common.no') }}</span>
                </td>
                <td
                  :data-label="t('resources.table.networks.usedBy')"
                  class="num"
                >
                  {{ usedByLabel(n) }}
                </td>
                <td :data-label="t('resources.table.networks.safeToRemove')">
                  <SafeToRemoveCell
                    :safe-to-remove="n.safeToRemove"
                    :unknown-reason="n.unknownReason"
                  />
                </td>
                <td
                  :data-label="t('resources.table.networks.actions')"
                  class="col-actions"
                >
                  <div
                    class="qa"
                    role="toolbar"
                    :aria-label="t('resources.table.actionsAriaLabel')"
                  >
                    <button
                      class="iconact"
                      :aria-label="t('resources.action.inspect')"
                      :title="t('resources.action.inspect')"
                      @click="openResource({
                        kind: 'network',
                        id: n.networkId,
                        name: n.name,
                        subline: n.driver,
                        consumers: n.usedBy,
                        safeToRemove: n.safeToRemove,
                        unknownReason: n.unknownReason,
                      }, 'inspect')"
                    >
                      <FileJson :size="15" />
                    </button>
                    <button
                      class="iconact"
                      :aria-label="t('resources.action.showConsumers')"
                      :title="t('resources.action.showConsumers')"
                      @click="openResource({
                        kind: 'network',
                        id: n.networkId,
                        name: n.name,
                        subline: n.driver,
                        consumers: n.usedBy,
                        safeToRemove: n.safeToRemove,
                        unknownReason: n.unknownReason,
                      }, 'consumers')"
                    >
                      <Share2 :size="15" />
                    </button>
                    <button
                      v-if="canAttemptRemoval()"
                      class="iconact iconact--danger"
                      :aria-label="t('resources.action.remove')"
                      :title="t('resources.action.remove')"
                      @click="openRemoval({
                        kind: 'network',
                        id: n.networkId,
                        name: n.name,
                        scope: removalScope('network', n.scope),
                        usedBy: n.usedBy,
                        safeToRemove: n.safeToRemove,
                        unknownReason: n.unknownReason,
                        blockedReason: removalBlock(n),
                        protectedByLabel: isProtectedByLabel(n.labels),
                      })"
                    >
                      <Trash2 :size="15" />
                    </button>
                    <BlockedBtn
                      v-else
                      :reason="removeBlockedReason(n)"
                      tip-end
                    >
                      <button
                        class="iconact"
                        aria-disabled="true"
                        :aria-label="t('resources.action.remove')"
                      >
                        <Trash2 :size="15" />
                      </button>
                    </BlockedBtn>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </TableScrollWrap>
      </div>
    </template>

    <!-- Volumes -->
    <template v-else-if="activeTab === 'volumes'">
      <EmptyState
        v-if="!filteredVolumes.length"
        :heading="t('resources.empty.volumes')"
        :cta-label="t('resources.empty.clearFilters')"
        @cta="clearFilters"
      >
        <template #icon>
          <FilterX :size="20" />
        </template>
      </EmptyState>
      <div
        v-else
        class="card resource-table-card"
      >
        <TableScrollWrap>
          <table class="tbl flip">
            <thead>
              <tr>
                <SortTh
                  sort-key="volumeName"
                  :active-key="sortKey"
                  :dir="sortDir"
                  @sort="handleSort"
                >
                  {{ t('resources.table.volumes.name') }}
                </SortTh>
                <th>{{ t('resources.table.volumes.driver') }}</th>
                <th>{{ t('resources.table.volumes.scope') }}</th>
                <th>{{ t('resources.table.volumes.mountpoint') }}</th>
                <SortTh
                  sort-key="usedBy"
                  :active-key="sortKey"
                  :dir="sortDir"
                  numeric
                  @sort="handleSort"
                >
                  {{ t('resources.table.volumes.usedBy') }}
                </SortTh>
                <th>{{ t('resources.table.volumes.lastSeenUsed') }}</th>
                <th>{{ t('resources.table.volumes.protected') }}</th>
                <th>{{ t('resources.table.volumes.reclaimCandidate') }}</th>
                <th class="col-actions">
                  {{ t('resources.table.volumes.actions') }}
                </th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="v in sortedVolumes"
                :key="v.volumeName"
                v-bind="{ [SHORTCUT_ROW_ATTR]: v.volumeName }"
                :tabindex="rowTabIndex(v.volumeName)"
              >
                <th
                  scope="row"
                  class="rowhead"
                >
                  {{ v.volumeName }}
                </th>
                <td
                  :data-label="t('resources.table.volumes.driver')"
                  class="subtle"
                >
                  {{ v.driver }}
                </td>
                <td
                  :data-label="t('resources.table.volumes.scope')"
                  class="subtle"
                >
                  {{ v.scope }}
                </td>
                <td
                  :data-label="t('resources.table.volumes.mountpoint')"
                  class="subtle mono res-path"
                >
                  {{ v.mountPoint ?? '—' }}
                </td>
                <td
                  :data-label="t('resources.table.volumes.usedBy')"
                  class="num"
                >
                  <!-- Volumes carry no separate safety column (Protected? and Reclaim candidate? are
                       their safety surface), so the Unknown state has to be explicit here or it would
                       be indistinguishable from a genuinely unused volume. -->
                  <SafeToRemoveCell
                    v-if="v.safeToRemove === 'unknown'"
                    :safe-to-remove="v.safeToRemove"
                    :unknown-reason="v.unknownReason"
                  />
                  <template v-else>
                    {{ usedByLabel(v) }}
                  </template>
                </td>
                <td
                  :data-label="t('resources.table.volumes.lastSeenUsed')"
                  class="subtle"
                >
                  {{ fmtDate(v.lastSeenUsedAt) }}
                </td>
                <td :data-label="t('resources.table.volumes.protected')">
                  <span
                    v-if="v.protected"
                    class="safe no"
                  >
                    <Shield :size="13" />
                    {{ t('resources.table.volumes.protectedYes') }}
                  </span>
                  <span
                    v-else
                    class="subtle"
                  >—</span>
                </td>
                <td :data-label="t('resources.table.volumes.reclaimCandidate')">
                  <span
                    v-if="v.reclaimCandidate"
                    class="ubadge u-avail"
                  >
                    <Trash2 :size="12" />
                    {{ t('resources.table.volumes.reclaimCandidateYes') }}
                  </span>
                  <span
                    v-else
                    class="subtle"
                  >—</span>
                </td>
                <td
                  :data-label="t('resources.table.volumes.actions')"
                  class="col-actions"
                >
                  <div
                    class="qa"
                    role="toolbar"
                    :aria-label="t('resources.table.actionsAriaLabel')"
                  >
                    <button
                      class="iconact"
                      :aria-label="t('resources.action.inspect')"
                      :title="t('resources.action.inspect')"
                      @click="openResource({
                        kind: 'volume',
                        id: v.volumeName,
                        name: v.volumeName,
                        subline: v.driver,
                        agentId: v.agentId ?? undefined,
                        consumers: v.usedBy,
                        safeToRemove: v.safeToRemove,
                        unknownReason: v.unknownReason,
                      }, 'inspect')"
                    >
                      <FileJson :size="15" />
                    </button>
                    <button
                      class="iconact"
                      :aria-label="t('resources.action.showConsumers')"
                      :title="t('resources.action.showConsumers')"
                      @click="openResource({
                        kind: 'volume',
                        id: v.volumeName,
                        name: v.volumeName,
                        subline: v.driver,
                        agentId: v.agentId ?? undefined,
                        consumers: v.usedBy,
                        safeToRemove: v.safeToRemove,
                        unknownReason: v.unknownReason,
                      }, 'consumers')"
                    >
                      <Share2 :size="15" />
                    </button>
                    <button
                      v-if="canAttemptRemoval()"
                      class="iconact iconact--danger"
                      :aria-label="t('resources.action.remove')"
                      :title="t('resources.action.remove')"
                      @click="openRemoval({
                        kind: 'volume',
                        id: v.volumeName,
                        name: v.volumeName,
                        agentId: v.agentId,
                        scope: removalScope('volume'),
                        usedBy: v.usedBy,
                        safeToRemove: v.safeToRemove,
                        unknownReason: v.unknownReason,
                        blockedReason: removalBlock(v),
                        protectedByLabel: v.protected,
                        lastSeenUsedAt: v.lastSeenUsedAt,
                      })"
                    >
                      <Trash2 :size="15" />
                    </button>
                    <BlockedBtn
                      v-else
                      :reason="removeBlockedReason(v)"
                      tip-end
                    >
                      <button
                        class="iconact"
                        aria-disabled="true"
                        :aria-label="t('resources.action.remove')"
                      >
                        <Trash2 :size="15" />
                      </button>
                    </BlockedBtn>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </TableScrollWrap>
      </div>
    </template>

    <!-- Configs -->
    <template v-else-if="activeTab === 'configs'">
      <EmptyState
        v-if="!filteredConfigs.length"
        :heading="t('resources.empty.configs')"
        :cta-label="t('resources.empty.clearFilters')"
        @cta="clearFilters"
      >
        <template #icon>
          <FilterX :size="20" />
        </template>
      </EmptyState>
      <div
        v-else
        class="card resource-table-card"
      >
        <TableScrollWrap>
          <table class="tbl flip">
            <thead>
              <tr>
                <SortTh
                  sort-key="name"
                  :active-key="sortKey"
                  :dir="sortDir"
                  @sort="handleSort"
                >
                  {{ t('resources.table.configs.name') }}
                </SortTh>
                <th>{{ t('resources.table.configs.created') }}</th>
                <SortTh
                  sort-key="usedBy"
                  :active-key="sortKey"
                  :dir="sortDir"
                  numeric
                  @sort="handleSort"
                >
                  {{ t('resources.table.configs.usedBy') }}
                </SortTh>
                <th>{{ t('resources.table.configs.labels') }}</th>
                <th>{{ t('resources.table.configs.safeToRemove') }}</th>
                <th class="col-actions">
                  {{ t('resources.table.configs.actions') }}
                </th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="c in sortedConfigs"
                :key="c.configId"
                v-bind="{ [SHORTCUT_ROW_ATTR]: c.configId }"
                :tabindex="rowTabIndex(c.configId)"
              >
                <th
                  scope="row"
                  class="rowhead"
                >
                  {{ c.name }}
                </th>
                <td
                  :data-label="t('resources.table.configs.created')"
                  class="subtle"
                >
                  {{ fmtDate(c.createdAt) }}
                </td>
                <td
                  :data-label="t('resources.table.configs.usedBy')"
                  class="num"
                >
                  {{ usedByLabel(c) }}
                </td>
                <td :data-label="t('resources.table.configs.labels')">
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
                <td :data-label="t('resources.table.configs.safeToRemove')">
                  <SafeToRemoveCell
                    :safe-to-remove="c.safeToRemove"
                    :unknown-reason="c.unknownReason"
                  />
                </td>
                <td
                  :data-label="t('resources.table.configs.actions')"
                  class="col-actions"
                >
                  <div
                    class="qa"
                    role="toolbar"
                    :aria-label="t('resources.table.actionsAriaLabel')"
                  >
                    <button
                      class="iconact"
                      :aria-label="t('resources.action.inspect')"
                      :title="t('resources.action.inspect')"
                      @click="openResource({
                        kind: 'config',
                        id: c.configId,
                        name: c.name,
                        subline: undefined,
                        consumers: c.usedBy,
                        safeToRemove: c.safeToRemove,
                        unknownReason: c.unknownReason,
                      }, 'inspect')"
                    >
                      <FileJson :size="15" />
                    </button>
                    <button
                      class="iconact"
                      :aria-label="t('resources.action.showConsumers')"
                      :title="t('resources.action.showConsumers')"
                      @click="openResource({
                        kind: 'config',
                        id: c.configId,
                        name: c.name,
                        subline: undefined,
                        consumers: c.usedBy,
                        safeToRemove: c.safeToRemove,
                        unknownReason: c.unknownReason,
                      }, 'consumers')"
                    >
                      <Share2 :size="15" />
                    </button>
                    <button
                      v-if="canAttemptRemoval()"
                      class="iconact iconact--danger"
                      :aria-label="t('resources.action.remove')"
                      :title="t('resources.action.remove')"
                      @click="openRemoval({
                        kind: 'config',
                        id: c.configId,
                        name: c.name,
                        scope: removalScope('config'),
                        usedBy: c.usedBy,
                        safeToRemove: c.safeToRemove,
                        unknownReason: c.unknownReason,
                        blockedReason: removalBlock(c),
                        protectedByLabel: isProtectedByLabel(c.labels),
                      })"
                    >
                      <Trash2 :size="15" />
                    </button>
                    <BlockedBtn
                      v-else
                      :reason="removeBlockedReason(c)"
                      tip-end
                    >
                      <button
                        class="iconact"
                        aria-disabled="true"
                        :aria-label="t('resources.action.remove')"
                      >
                        <Trash2 :size="15" />
                      </button>
                    </BlockedBtn>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </TableScrollWrap>
      </div>
    </template>

    <!-- Secrets -->
    <template v-else-if="activeTab === 'secrets'">
      <EmptyState
        v-if="!filteredSecrets.length"
        :heading="t('resources.empty.secrets')"
        :cta-label="t('resources.empty.clearFilters')"
        @cta="clearFilters"
      >
        <template #icon>
          <FilterX :size="20" />
        </template>
      </EmptyState>
      <div
        v-else
        class="card resource-table-card"
      >
        <div class="res-note">
          <EyeOff
            :size="14"
            :stroke-width="1.75"
          />
          {{ t('resources.table.secrets.metadataOnly') }}
        </div>
        <TableScrollWrap>
          <table class="tbl flip">
            <thead>
              <tr>
                <SortTh
                  sort-key="name"
                  :active-key="sortKey"
                  :dir="sortDir"
                  @sort="handleSort"
                >
                  {{ t('resources.table.secrets.name') }}
                </SortTh>
                <th>{{ t('resources.table.secrets.created') }}</th>
                <SortTh
                  sort-key="usedBy"
                  :active-key="sortKey"
                  :dir="sortDir"
                  numeric
                  @sort="handleSort"
                >
                  {{ t('resources.table.secrets.usedBy') }}
                </SortTh>
                <th>{{ t('resources.table.secrets.labels') }}</th>
                <th>{{ t('resources.table.secrets.safeToRemove') }}</th>
                <th class="col-actions">
                  {{ t('resources.table.secrets.actions') }}
                </th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="s in sortedSecrets"
                :key="s.secretId"
                v-bind="{ [SHORTCUT_ROW_ATTR]: s.secretId }"
                :tabindex="rowTabIndex(s.secretId)"
              >
                <th
                  scope="row"
                  class="rowhead"
                >
                  {{ s.name }}
                </th>
                <td
                  :data-label="t('resources.table.secrets.created')"
                  class="subtle"
                >
                  {{ fmtDate(s.createdAt) }}
                </td>
                <td
                  :data-label="t('resources.table.secrets.usedBy')"
                  class="num"
                >
                  {{ usedByLabel(s) }}
                </td>
                <td :data-label="t('resources.table.secrets.labels')">
                  <span class="subtle">—</span>
                </td>
                <td :data-label="t('resources.table.secrets.safeToRemove')">
                  <SafeToRemoveCell
                    :safe-to-remove="s.safeToRemove"
                    :unknown-reason="s.unknownReason"
                  />
                </td>
                <td
                  :data-label="t('resources.table.secrets.actions')"
                  class="col-actions"
                >
                  <div
                    class="qa"
                    role="toolbar"
                    :aria-label="t('resources.table.actionsAriaLabel')"
                  >
                    <button
                      class="iconact"
                      :aria-label="t('resources.action.inspect')"
                      :title="t('resources.action.inspect')"
                      @click="openResource({
                        kind: 'secret',
                        id: s.secretId,
                        name: s.name,
                        subline: undefined,
                        consumers: s.usedBy,
                        safeToRemove: s.safeToRemove,
                        unknownReason: s.unknownReason,
                      }, 'inspect')"
                    >
                      <FileJson :size="15" />
                    </button>
                    <button
                      class="iconact"
                      :aria-label="t('resources.action.showConsumers')"
                      :title="t('resources.action.showConsumers')"
                      @click="openResource({
                        kind: 'secret',
                        id: s.secretId,
                        name: s.name,
                        subline: undefined,
                        consumers: s.usedBy,
                        safeToRemove: s.safeToRemove,
                        unknownReason: s.unknownReason,
                      }, 'consumers')"
                    >
                      <Share2 :size="15" />
                    </button>
                    <button
                      v-if="canAttemptRemoval()"
                      class="iconact iconact--danger"
                      :aria-label="t('resources.action.remove')"
                      :title="t('resources.action.remove')"
                      @click="openRemoval({
                        kind: 'secret',
                        id: s.secretId,
                        name: s.name,
                        scope: removalScope('secret'),
                        usedBy: s.usedBy,
                        safeToRemove: s.safeToRemove,
                        unknownReason: s.unknownReason,
                        blockedReason: removalBlock(s),
                        protectedByLabel: isProtectedByLabel(s.labels),
                      })"
                    >
                      <Trash2 :size="15" />
                    </button>
                    <BlockedBtn
                      v-else
                      :reason="removeBlockedReason(s)"
                      tip-end
                    >
                      <button
                        class="iconact"
                        aria-disabled="true"
                        :aria-label="t('resources.action.remove')"
                      >
                        <Trash2 :size="15" />
                      </button>
                    </BlockedBtn>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </TableScrollWrap>
      </div>
    </template>

    <!-- Images -->
    <template v-else>
      <div v-if="imagesPending || imagesError" />
      <div v-else-if="filteredImages.length === 0 && ql">
        <EmptyState
          :heading="t('resources.empty.noMatch')"
          :body="t('resources.empty.clearFilters')"
        >
          <template #icon>
            <Layers :size="20" />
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
      <div
        v-else
        class="card resource-table-card"
      >
        <!-- Said once, above the table, rather than on every re-check button: the whole tab is
             read-only, and a check that changed something would be the one thing it must not do. -->
        <div class="res-note">
          <Eye
            :size="14"
            :stroke-width="1.75"
          />
          {{ t('resources.images.monitorOnly') }}
        </div>
        <TableScrollWrap>
          <table class="tbl flip imgtbl">
            <thead>
              <tr>
                <SortTh
                  sort-key="imageRef"
                  :active-key="sortKey"
                  :dir="sortDir"
                  @sort="handleSort"
                >
                  {{ t('resources.images.col.imageRef') }}
                </SortTh>
                <SortTh
                  sort-key="registry"
                  :active-key="sortKey"
                  :dir="sortDir"
                  @sort="handleSort"
                >
                  {{ t('resources.images.col.registry') }}
                </SortTh>
                <SortTh
                  sort-key="updateState"
                  :active-key="sortKey"
                  :dir="sortDir"
                  @sort="handleSort"
                >
                  {{ t('resources.images.col.updateState') }}
                </SortTh>
                <SortTh
                  sort-key="releaseStatus"
                  :active-key="sortKey"
                  :dir="sortDir"
                  @sort="handleSort"
                >
                  {{ t('resources.images.col.release') }}
                </SortTh>
                <SortTh
                  sort-key="sizeBytes"
                  :active-key="sortKey"
                  :dir="sortDir"
                  @sort="handleSort"
                >
                  {{ t('resources.images.col.size') }}
                </SortTh>
                <SortTh
                  sort-key="failureClass"
                  :active-key="sortKey"
                  :dir="sortDir"
                  @sort="handleSort"
                >
                  {{ t('resources.images.col.failureClass') }}
                </SortTh>
                <SortTh
                  sort-key="policySource"
                  :active-key="sortKey"
                  :dir="sortDir"
                  @sort="handleSort"
                >
                  {{ t('resources.images.col.policySource') }}
                </SortTh>
                <SortTh
                  sort-key="runningDigest"
                  :active-key="sortKey"
                  :dir="sortDir"
                  @sort="handleSort"
                >
                  {{ t('resources.images.col.runningDigest') }}
                </SortTh>
                <SortTh
                  sort-key="remoteDigest"
                  :active-key="sortKey"
                  :dir="sortDir"
                  @sort="handleSort"
                >
                  {{ t('resources.images.col.remoteDigest') }}
                </SortTh>
                <SortTh
                  sort-key="lastCheckAt"
                  :active-key="sortKey"
                  :dir="sortDir"
                  @sort="handleSort"
                >
                  {{ t('resources.images.col.lastCheckAt') }}
                </SortTh>
                <th class="num">
                  {{ t('resources.images.col.usedBy') }}
                </th>
                <th class="col-actions">
                  {{ t('resources.images.col.actions') }}
                </th>
              </tr>
            </thead>
            <tbody>
              <template
                v-for="img in sortedImages"
                :key="img.imageRef"
              >
                <tr
                  v-bind="{ [SHORTCUT_ROW_ATTR]: img.imageRef }"
                  :tabindex="rowTabIndex(img.imageRef)"
                >
                  <th
                    scope="row"
                    class="rowhead mono"
                  >
                    <button
                      v-if="img.nodes && img.nodes.length > 1"
                      class="expand-btn"
                      :title="t('resources.images.multiArchTitle', { n: img.nodes.length })"
                      @click.stop="toggleImageExpand(img.imageRef)"
                    >
                      {{ img.imageRef }}
                      <span class="expand-hint faint">{{ expandedImageRefs.has(img.imageRef) ? t('resources.images.multiArchCollapse', { n: img.nodes.length }) : t('resources.images.multiArchExpand', { n: img.nodes.length }) }}</span>
                    </button>
                    <span v-else>{{ img.imageRef }}</span>
                  </th>
                  <td
                    :data-label="t('resources.images.col.registry')"
                    class="faint"
                  >
                    {{ img.registry ?? '—' }}
                    <TooltipProvider
                      v-if="img.anonymous"
                      :delay-duration="150"
                    >
                      <Tooltip>
                        <TooltipTrigger as-child>
                          <span
                            class="label-chip"
                            tabindex="0"
                          >{{ t('resources.images.anonymousLabel') }}</span>
                        </TooltipTrigger>
                        <TooltipContent side="top">
                          {{ t('resources.images.anonymousTooltip') }}
                        </TooltipContent>
                      </Tooltip>
                    </TooltipProvider>
                  </td>
                  <td :data-label="t('resources.images.col.updateState')">
                    <UpdateBadge
                      :update-status="img.updateState ?? undefined"
                      :decision="img.decision ?? undefined"
                      :reason="img.reason ?? undefined"
                    />
                  </td>
                  <td :data-label="t('resources.images.col.release')">
                    <span
                      v-if="img.releaseStatus"
                      :class="releasePillClass(img.releaseStatus)"
                    >
                      <span class="d" />
                      {{ releaseLabel(img.releaseStatus) }}
                    </span>
                    <span
                      v-else
                      class="faint"
                    >—</span>
                  </td>
                  <td
                    :data-label="t('resources.images.col.size')"
                    class="num faint"
                  >
                    <!-- Absent is not zero: nothing has sized this reference, and a 0 B here would
                         claim an empty image. -->
                    {{ img.sizeBytes == null ? '—' : formatBytes(img.sizeBytes) }}
                  </td>
                  <td :data-label="t('resources.images.col.failureClass')">
                    <span
                      v-if="img.failureClass"
                      class="failure-chip"
                    >{{ img.failureClass }}</span>
                    <span
                      v-else
                      class="faint"
                    >—</span>
                  </td>
                  <td
                    :data-label="t('resources.images.col.policySource')"
                    class="faint"
                  >
                    {{ img.policySource ?? '—' }}
                  </td>
                  <td
                    :data-label="t('resources.images.col.runningDigest')"
                    class="mono faint"
                  >
                    {{ img.runningDigest ? img.runningDigest.slice(0, 19) : '—' }}
                  </td>
                  <td :data-label="t('resources.images.col.remoteDigest')">
                    <span
                      :class="remoteDigestCell(img).cls"
                      :title="remoteDigestCell(img).title"
                    >{{ remoteDigestCell(img).text }}</span>
                  </td>
                  <td :data-label="t('resources.images.col.lastCheckAt')">
                    <span
                      v-if="checkStates[img.imageRef] === 'running'"
                      class="lc checking"
                      aria-live="polite"
                    >
                      <Loader
                        :size="12"
                        class="m-spin"
                        aria-hidden="true"
                      />{{ t('resources.images.checking') }}
                    </span>
                    <template v-else-if="img.lastCheckAt">
                      <!-- Toned by the LAST check's outcome, not by whether one ever succeeded: a
                           timestamp that reads as fresh while the check behind it failed is how an
                           operator concludes there is no update when nobody knows. -->
                      <div :class="['lc', { fail: !!img.failureClass }]">
                        {{ new Date(img.lastCheckAt).toLocaleString() }}
                      </div>
                      <div class="last-success-sub">
                        {{ img.lastSuccessAt
                          ? t('resources.images.lastSuccessAtTooltip', { when: new Date(img.lastSuccessAt).toLocaleString() })
                          : t('resources.images.lastSuccessAtNever') }}
                      </div>
                    </template>
                    <span
                      v-else
                      class="lc none"
                    >—</span>
                  </td>
                  <td
                    :data-label="t('resources.images.col.usedBy')"
                    class="num faint"
                  >
                    {{ (img.usedByServices?.length ?? 0) + (img.usedByContainers?.length ?? 0) }}
                  </td>
                  <td
                    :data-label="t('resources.images.col.actions')"
                    class="col-actions"
                  >
                    <div
                      class="qa"
                      role="toolbar"
                      :aria-label="t('resources.actionsForAriaLabel', { name: img.imageRef })"
                    >
                      <button
                        v-if="checkStates[img.imageRef] === 'running'"
                        class="iconact is-running"
                        disabled
                        aria-live="polite"
                        :title="t('resources.images.recheckRunning')"
                        :aria-label="t('resources.images.recheckRunningLabel')"
                      >
                        <Loader
                          :size="15"
                          class="m-spin"
                        />
                      </button>
                      <button
                        v-else-if="checkStates[img.imageRef] === 'done'"
                        class="iconact is-done"
                        disabled
                        :title="t('resources.images.recheckDone')"
                        :aria-label="t('resources.images.recheckDone')"
                      >
                        <Check :size="15" />
                      </button>
                      <button
                        v-else
                        class="iconact"
                        :title="img.updateState === 'pinned'
                          ? t('resources.images.recheckPinnedTitle')
                          : t('resources.images.recheckTitle')"
                        :aria-label="t('resources.images.recheck')"
                        @click.stop="handleRecheckImage(img.imageRef)"
                      >
                        <RefreshCw :size="15" />
                      </button>
                      <button
                        class="iconact"
                        :aria-label="t('resources.action.inspect')"
                        :title="t('resources.action.inspect')"
                        @click.stop="openResource(imageTarget(img), 'inspect')"
                      >
                        <FileJson :size="15" />
                      </button>
                      <button
                        class="iconact"
                        :aria-label="t('resources.action.showConsumers')"
                        :title="t('resources.action.showConsumers')"
                        @click.stop="openResource(imageTarget(img), 'consumers')"
                      >
                        <Share2 :size="15" />
                      </button>
                    </div>
                  </td>
                </tr>
                <!-- Multi-arch expansion row -->
                <tr
                  v-if="expandedImageRefs.has(img.imageRef) && img.nodes && img.nodes.length"
                  class="multiarch-row"
                >
                  <td
                    :data-label="t('resources.images.platforms')"
                    :colspan="12"
                  >
                    <div class="multiarch-wrap">
                      <div
                        v-if="img.indexDigest"
                        class="multiarch-index mono faint"
                      >
                        {{ t('resources.images.indexDigest') }}: {{ img.indexDigest.slice(0, 19) }}
                      </div>
                      <table class="multiarch-tbl">
                        <thead>
                          <tr>
                            <th>{{ t('resources.images.platform') }}</th>
                            <th>{{ t('resources.images.node') }}</th>
                            <th>{{ t('resources.images.digest') }}</th>
                          </tr>
                        </thead>
                        <tbody>
                          <tr
                            v-for="nd in img.nodes"
                            :key="nd.nodeId + nd.platform"
                          >
                            <td class="mono">
                              {{ nd.platform }}
                            </td>
                            <td class="faint">
                              {{ nd.nodeId.slice(0, 12) }}
                            </td>
                            <td class="mono faint">
                              {{ nd.digest ? nd.digest.slice(0, 19) : '—' }}
                            </td>
                          </tr>
                        </tbody>
                      </table>
                    </div>
                  </td>
                </tr>
              </template>
            </tbody>
          </table>
        </TableScrollWrap>
      </div>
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
/* A row reached with j/k takes real focus, so it shows the same ring every other focusable surface
   in the console does. Rows are only focusable while the keyboard is walking them (roving
   tabindex), so this never fires for a mouse user. */
.tbl tbody tr:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: -2px;
}

/* The one action on this page that destroys something reads as destructive on hover, rather than
   looking like the neutral icon buttons beside it. */
.iconact--danger:hover {
  color: var(--danger);
  border-color: var(--danger-border, var(--danger));
}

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

.last-success-sub {
  font-size: var(--text-sm);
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
  gap: var(--space-2);
  flex-wrap: wrap;
  margin-bottom: var(--space-3-5);
}

.fb-count {
  font-size: var(--text-caption);
  color: var(--fg-faint);
  margin-left: auto;
}

.resource-table-card {
  overflow: hidden;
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

.failure-chip {
  display: inline-block;
  padding: 1px var(--space-2);
  border-radius: var(--radius-xs);
  font-size: var(--text-micro);
  font-weight: var(--weight-semibold);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  background: var(--danger-bg);
  color: var(--danger);
}

.expand-btn {
  background: none;
  border: none;
  cursor: pointer;
  font: inherit;
  color: inherit;
  padding: 0;
  text-align: left;
}

/* Digest evidence. Same-as-running is quiet on purpose; a differing digest borrows the warn tone
   the forensics vocabulary uses for a diff; and an absent answer is faint, never "same". */
.imgtbl .dg {
  font-family: var(--font-mono);
  font-size: var(--text-caption);
  color: var(--fg-muted);
  white-space: nowrap;
}

.imgtbl .dg.diff {
  color: var(--warn-fg);
}

.imgtbl .dg.none {
  color: var(--fg-faint);
}

.imgtbl .lc {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  font-size: var(--text-caption);
  color: var(--fg-subtle);
  white-space: nowrap;
}

.imgtbl .lc.fail {
  color: var(--danger-fg);
}

.imgtbl .lc.none {
  color: var(--fg-faint);
}

.multiarch-row td {
  background: var(--surface-2);
  padding: 0;
}

.multiarch-wrap {
  padding: var(--space-2) var(--space-4);
}

.multiarch-index {
  font-size: var(--text-caption);
  margin-bottom: var(--space-2);
}

.multiarch-tbl {
  width: 100%;
  border-collapse: collapse;
  font-size: var(--text-caption);
}

.multiarch-tbl th,
.multiarch-tbl td {
  padding: 2px var(--space-3);
  text-align: left;
  border-bottom: 1px solid var(--border-subtle);
}

.multiarch-tbl th {
  font-weight: var(--weight-medium);
  color: var(--fg-muted);
}
</style>
