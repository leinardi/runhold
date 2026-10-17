/*
 * This file is part of Runhold.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * Runhold is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * Runhold is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
 */

// The per-kind presentation of the Resources page: what identifies a row, which columns a kind's
// table shows, what the search box matches, and how a row reads as a drawer or removal target. It
// is presentation only. The page still owns every query, the filters and the sort; the registry
// only turns rows the page already fetched into ids, cells and targets.

import type { components } from '@/api/types.gen'
import type { Image } from '@/api/images'
import type { Volume } from '@/api/volumes'
import type { ResourceTarget } from '@/lib/runtimePanelTarget'
import type { RemovalTarget, ResourceKind } from '@/composables/useResourceRemoval'

type Network = components['schemas']['Network']
type SwarmConfig = components['schemas']['SwarmConfig']
type SwarmSecret = components['schemas']['SwarmSecret']

/** The Resources tabs, in the order the tab strip shows them. */
export const RES_TAB_IDS = ['networks', 'volumes', 'configs', 'secrets', 'images'] as const

export type ResTab = typeof RES_TAB_IDS[number]

/** The tab a /resources/:type path names, or Networks for a path naming none, or none it knows. */
export function tabFromRouteParam(value: unknown): ResTab {
  const raw = Array.isArray(value) ? value[0] : value
  return RES_TAB_IDS.find((tab) => tab === raw) ?? 'networks'
}

export type SafeToRemove = components['schemas']['SafeToRemove']

/** The translate function a kind's copy is read through, so every key stays a literal here. */
export type Translate = (key: string) => string

/** A row of one of the four removable kinds: the consumer-safety facts every such table shows. */
export interface RemovableRow {
  usedBy: components['schemas']['ResourceConsumer'][]
  safeToRemove: SafeToRemove
  unknownReason?: string | null
  removalEligible: boolean
  removalBlockedReason?: string | null
}

interface ColumnBase {
  label: (t: Translate) => string
}

/** One column of a removable kind's table, by what its cell renders. */
export type ResourceColumn<Row> = ColumnBase & (
  | { cell: 'rowhead'; sortKey: string; text(row: Row): string }
  | { cell: 'text'; sortKey?: string; text(row: Row): string; class: string }
  | { cell: 'yesNo'; flag(row: Row): boolean }
  | { cell: 'usedBy'; sortKey: string; unknownInCell?: boolean }
  | { cell: 'age'; date(row: Row): string | null | undefined }
  | { cell: 'utcDate'; date(row: Row): string | null | undefined }
  | { cell: 'labels'; labels(row: Row): string[] }
  | { cell: 'safeToRemove' }
  | { cell: 'protected'; flag(row: Row): boolean }
  | { cell: 'reclaim'; flag(row: Row): boolean }
  | { cell: 'actions' }
)

/** What every tab, Images included, answers from the registry. */
export interface ResourceKindBase<Row> {
  key: ResTab
  rowId(row: Row): string
  searchFields: readonly (keyof Row & string)[]
  supportsSafeFilter: boolean
}

/** A removable kind: networks, volumes, configs and secrets. */
export interface RemovableKind<Row extends RemovableRow> extends ResourceKindBase<Row> {
  resourceKind: ResourceKind
  columns: readonly ResourceColumn<Row>[]
  kindNoun: (t: Translate) => string
  /** The empty tab's heading: filtered to nothing, or nothing reported at all. */
  emptyHeading: (t: Translate, filtered: boolean) => string
  /** Secrets say once, above the table, that only their metadata is shown. */
  metadataOnlyNote: boolean
  /** What the removal affects: the whole cluster, or the one node the resource lives on. */
  removalScope(row: Row): 'cluster' | 'node'
  drawerTarget(row: Row): ResourceTarget
  removalTarget(row: Row, blockedReason: string | null): RemovalTarget
}

/** True when the row matches the lowercased search query on any of the kind's search fields. */
export function matchesSearch<Row>(row: Row, fields: readonly (keyof Row & string)[], query: string): boolean {
  if (!query) return true

  return fields.some((field) => String(row[field] ?? '').toLowerCase().includes(query))
}

// The protect label as the API returns it: raw label JSON on networks, configs and secrets, and a
// computed flag on volumes (where it is part of the reclaim verdict).
function isProtectedByLabel(labels: Record<string, string> | null | undefined): boolean {
  return labels?.['runhold.prune.protect'] === 'true'
}

// Accepts null as well as undefined: the API emits `labels: null` for a resource that has none,
// which the schema now declares nullable.
function fmtLabels(labels: Record<string, string> | null | undefined): string[] {
  if (!labels) return []
  return Object.entries(labels).map(([k, v]) => `${k}=${v}`)
}

const actions = { cell: 'actions' } as const

export const NETWORKS: RemovableKind<Network> = {
  key: 'networks',
  resourceKind: 'network',
  rowId: (row) => row.networkId,
  searchFields: ['name', 'driver', 'scope'],
  supportsSafeFilter: true,
  metadataOnlyNote: false,
  columns: [
    { cell: 'rowhead', label: (t) => t('resources.table.networks.name'), sortKey: 'name', text: (row) => row.name },
    { cell: 'text', label: (t) => t('resources.table.networks.driver'), sortKey: 'driver', text: (row) => row.driver, class: 'subtle' },
    { cell: 'text', label: (t) => t('resources.table.networks.scope'), text: (row) => row.scope, class: 'subtle' },
    { cell: 'yesNo', label: (t) => t('resources.table.networks.attachable'), flag: (row) => !!row.attachable },
    { cell: 'yesNo', label: (t) => t('resources.table.networks.internal'), flag: (row) => !!row.internal },
    { cell: 'usedBy', label: (t) => t('resources.table.networks.usedBy'), sortKey: 'usedBy' },
    { cell: 'safeToRemove', label: (t) => t('resources.table.networks.safeToRemove') },
    { ...actions, label: (t) => t('resources.table.networks.actions') },
  ],
  kindNoun: (t) => t('resources.removal.kind.network'),
  emptyHeading: (t, filtered) => (filtered ? t('resources.empty.networks.noMatch') : t('resources.empty.networks.none')),
  // Swarm-scoped objects — overlay networks, configs and secrets — are gone everywhere at once; a
  // local network or a volume is gone on one node, and another node may hold a different resource
  // of the same name.
  removalScope: (row) => (row.scope === 'swarm' ? 'cluster' : 'node'),
  drawerTarget: (row) => ({
    kind: 'network',
    id: row.networkId,
    name: row.name,
    subline: row.driver,
    consumers: row.usedBy,
    safeToRemove: row.safeToRemove,
    unknownReason: row.unknownReason,
  }),
  removalTarget: (row, blockedReason) => ({
    kind: 'network',
    id: row.networkId,
    name: row.name,
    scope: NETWORKS.removalScope(row),
    usedBy: row.usedBy,
    safeToRemove: row.safeToRemove,
    unknownReason: row.unknownReason,
    blockedReason,
    protectedByLabel: isProtectedByLabel(row.labels),
  }),
}

export const VOLUMES: RemovableKind<Volume> = {
  key: 'volumes',
  resourceKind: 'volume',
  rowId: (row) => row.volumeName,
  searchFields: ['volumeName', 'driver'],
  supportsSafeFilter: true,
  metadataOnlyNote: false,
  columns: [
    { cell: 'rowhead', label: (t) => t('resources.table.volumes.name'), sortKey: 'volumeName', text: (row) => row.volumeName },
    { cell: 'text', label: (t) => t('resources.table.volumes.driver'), text: (row) => row.driver, class: 'subtle' },
    { cell: 'text', label: (t) => t('resources.table.volumes.mountpoint'), text: (row) => row.mountPoint ?? '—', class: 'subtle mono res-path' },
    // Volumes carry no separate safety column (Protected? and Reclaim candidate? are their safety
    // surface), so the Unknown state has to be explicit in Used by or it would be indistinguishable
    // from a genuinely unused volume.
    { cell: 'usedBy', label: (t) => t('resources.table.volumes.usedBy'), sortKey: 'usedBy', unknownInCell: true },
    { cell: 'age', label: (t) => t('resources.table.volumes.lastSeenUsed'), date: (row) => row.lastSeenUsedAt },
    { cell: 'protected', label: (t) => t('resources.table.volumes.protected'), flag: (row) => !!row.protected },
    { cell: 'reclaim', label: (t) => t('resources.table.volumes.reclaimCandidate'), flag: (row) => !!row.reclaimCandidate },
    { ...actions, label: (t) => t('resources.table.volumes.actions') },
  ],
  kindNoun: (t) => t('resources.removal.kind.volume'),
  emptyHeading: (t, filtered) => (filtered ? t('resources.empty.volumes.noMatch') : t('resources.empty.volumes.none')),
  removalScope: () => 'node',
  drawerTarget: (row) => ({
    kind: 'volume',
    id: row.volumeName,
    name: row.volumeName,
    subline: row.driver,
    agentId: row.agentId ?? undefined,
    consumers: row.usedBy,
    safeToRemove: row.safeToRemove,
    unknownReason: row.unknownReason,
  }),
  removalTarget: (row, blockedReason) => ({
    kind: 'volume',
    id: row.volumeName,
    name: row.volumeName,
    agentId: row.agentId,
    scope: VOLUMES.removalScope(row),
    usedBy: row.usedBy,
    safeToRemove: row.safeToRemove,
    unknownReason: row.unknownReason,
    blockedReason,
    protectedByLabel: row.protected,
    lastSeenUsedAt: row.lastSeenUsedAt,
  }),
}

export const CONFIGS: RemovableKind<SwarmConfig> = {
  key: 'configs',
  resourceKind: 'config',
  rowId: (row) => row.configId,
  searchFields: ['name'],
  supportsSafeFilter: true,
  metadataOnlyNote: false,
  columns: [
    { cell: 'rowhead', label: (t) => t('resources.table.configs.name'), sortKey: 'name', text: (row) => row.name },
    { cell: 'utcDate', label: (t) => t('resources.table.configs.created'), date: (row) => row.createdAt },
    { cell: 'usedBy', label: (t) => t('resources.table.configs.usedBy'), sortKey: 'usedBy' },
    { cell: 'labels', label: (t) => t('resources.table.configs.labels'), labels: (row) => fmtLabels(row.labels) },
    { cell: 'safeToRemove', label: (t) => t('resources.table.configs.safeToRemove') },
    { ...actions, label: (t) => t('resources.table.configs.actions') },
  ],
  kindNoun: (t) => t('resources.removal.kind.config'),
  emptyHeading: (t, filtered) => (filtered ? t('resources.empty.configs.noMatch') : t('resources.empty.configs.none')),
  removalScope: () => 'cluster',
  drawerTarget: (row) => ({
    kind: 'config',
    id: row.configId,
    name: row.name,
    subline: undefined,
    consumers: row.usedBy,
    safeToRemove: row.safeToRemove,
    unknownReason: row.unknownReason,
  }),
  removalTarget: (row, blockedReason) => ({
    kind: 'config',
    id: row.configId,
    name: row.name,
    scope: CONFIGS.removalScope(row),
    usedBy: row.usedBy,
    safeToRemove: row.safeToRemove,
    unknownReason: row.unknownReason,
    blockedReason,
    protectedByLabel: isProtectedByLabel(row.labels),
  }),
}

export const SECRETS: RemovableKind<SwarmSecret> = {
  key: 'secrets',
  resourceKind: 'secret',
  rowId: (row) => row.secretId,
  searchFields: ['name'],
  supportsSafeFilter: true,
  metadataOnlyNote: true,
  columns: [
    { cell: 'rowhead', label: (t) => t('resources.table.secrets.name'), sortKey: 'name', text: (row) => row.name },
    { cell: 'utcDate', label: (t) => t('resources.table.secrets.created'), date: (row) => row.createdAt },
    { cell: 'usedBy', label: (t) => t('resources.table.secrets.usedBy'), sortKey: 'usedBy' },
    // A secret's labels are metadata, never its value, and are listed as a config's are.
    { cell: 'labels', label: (t) => t('resources.table.secrets.labels'), labels: (row) => fmtLabels(row.labels) },
    { cell: 'safeToRemove', label: (t) => t('resources.table.secrets.safeToRemove') },
    { ...actions, label: (t) => t('resources.table.secrets.actions') },
  ],
  kindNoun: (t) => t('resources.removal.kind.secret'),
  emptyHeading: (t, filtered) => (filtered ? t('resources.empty.secrets.noMatch') : t('resources.empty.secrets.none')),
  removalScope: () => 'cluster',
  drawerTarget: (row) => ({
    kind: 'secret',
    id: row.secretId,
    name: row.name,
    subline: undefined,
    consumers: row.usedBy,
    safeToRemove: row.safeToRemove,
    unknownReason: row.unknownReason,
  }),
  removalTarget: (row, blockedReason) => ({
    kind: 'secret',
    id: row.secretId,
    name: row.name,
    scope: SECRETS.removalScope(row),
    usedBy: row.usedBy,
    safeToRemove: row.safeToRemove,
    unknownReason: row.unknownReason,
    blockedReason,
    protectedByLabel: isProtectedByLabel(row.labels),
  }),
}

/** The Images table's columns before Actions, in the order it shows them; its header draws from it. */
export const IMAGE_COLUMNS = [
  'imageRef',
  'registry',
  'updateState',
  'releaseStatus',
  'sizeBytes',
  'failureClass',
  'policySource',
  'runningDigest',
  'remoteDigest',
  'lastCheckAt',
  'usedBy',
] as const

export type ImageColumn = (typeof IMAGE_COLUMNS)[number]

// A digest is a hash: its order means nothing, so the two digest columns are the only ones that do
// not sort.
const UNSORTED_IMAGE_COLUMNS = ['runningDigest', 'remoteDigest'] as const

type ImageSortKey = Exclude<ImageColumn, (typeof UNSORTED_IMAGE_COLUMNS)[number]>

export function isImageSortKey(column: ImageColumn): column is ImageSortKey {
  return !(UNSORTED_IMAGE_COLUMNS as readonly ImageColumn[]).includes(column)
}

/** The Images table's sortable columns, which the page validates a restored sort against. */
const IMAGE_SORT_KEYS: readonly ImageSortKey[] = IMAGE_COLUMNS.filter(isImageSortKey)

// Images have no consumer-safety verdict and are never removed from this view, so they answer only
// what every tab does: their row id and what the search box matches.
export const IMAGES: ResourceKindBase<Image> = {
  key: 'images',
  rowId: (row) => row.imageRef,
  searchFields: ['imageRef', 'updateState', 'policySource'],
  supportsSafeFilter: false,
}

/** The removable kinds by the kind name a removal target carries. */
export const REMOVABLE_KINDS: Record<ResourceKind, Pick<RemovableKind<RemovableRow>, 'kindNoun'>> = {
  network: NETWORKS,
  volume: VOLUMES,
  config: CONFIGS,
  secret: SECRETS,
}

// Each tab's own answer, the one the page reads to show the Safe to remove chip.
const SAFE_FILTER_BY_TAB: Record<ResTab, boolean> = {
  networks: NETWORKS.supportsSafeFilter,
  volumes: VOLUMES.supportsSafeFilter,
  configs: CONFIGS.supportsSafeFilter,
  secrets: SECRETS.supportsSafeFilter,
  images: IMAGES.supportsSafeFilter,
}

/**
 * Drops a chip from a URL naming a tab that never shows it — Safe to remove only where the kind
 * supports it, Check failed only on Images — so a hand-edited URL does not set a filter that
 * narrows nothing and still offers Clear filters. Read through the route, which a reconcile has
 * already moved to the new tab.
 */
export function tabChipParsers(tab: () => ResTab): Record<'safe' | 'failed', (raw: string) => string | undefined> {
  return {
    safe: (raw) => (SAFE_FILTER_BY_TAB[tab()] ? raw : undefined),
    failed: (raw) => (tab() === 'images' ? raw : undefined),
  }
}

function columnSortKeys<Row>(columns: readonly ResourceColumn<Row>[]): string[] {
  return columns.flatMap((column) => ('sortKey' in column && column.sortKey ? [column.sortKey] : []))
}

/**
 * The keys each tab's table can sort by. A sort restored from the URL is honoured only when the
 * showing tab has that column — a key from another tab, or a hand-edited one, leaves it unsorted.
 */
export const RESOURCE_SORT_KEYS: Record<ResTab, readonly string[]> = {
  networks: columnSortKeys(NETWORKS.columns),
  volumes: columnSortKeys(VOLUMES.columns),
  configs: columnSortKeys(CONFIGS.columns),
  secrets: columnSortKeys(SECRETS.columns),
  images: IMAGE_SORT_KEYS,
}
