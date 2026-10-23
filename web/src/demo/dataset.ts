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

// Ingests docs/design_system/ui_kits/console/data.js as a typed ES module.
// The source file is a browser IIFE; we eval it in isolation via new Function
// so data.js remains the single source of truth with no duplication.
// `virtual:demo-data` is provided by the demoDataPlugin in vite.config.ts.

import rawDataJs from 'virtual:demo-data'

import type { components } from '@/api/types.gen'

// The release answer, in the shape the API reports it. The fixtures state it directly rather than
// in the prototype's own `major`/`releases` shorthand: the Vue app renders the API's object, and a
// second shape here would be a second thing to keep true.
export type DLRelease = components['schemas']['ReleaseInfo']

// [count, human-readable size] — the design-system prototype's compact tuple form for a single
// prune category (docs/design_system/ui_kits/console/data.js).
export type DLPruneCategory = [count: number, size: string]

export interface DLNodePrune {
  containers: DLPruneCategory
  images: DLPruneCategory
  buildcache: DLPruneCategory
  networks: DLPruneCategory
  volumes: DLPruneCategory
  total: string
}

// An enrolled agent. Not the same set as nodes: an agent can be enrolled and bound to no node.
export interface DLAgent {
  id: string
  hostname: string
  node: string | null
  status: string
  version: string
  enrolled: string
  lastSeen: string
  lastError: string | null
  /** When an admin withdrew this agent's credential, absent while it is enrolled. */
  revoked?: string
}

export interface DLNode {
  id: string
  role: string
  swarm: string
  agent: string
  lastSeen: string
  cpu: number
  mem: number
  cpus: number
  memTotal: string
  services: number
  containers: number
  leader: boolean
  addr: string
  engine: string
  disk: { total: string; used: string; reclaimable: string }
  prune: DLNodePrune | null
  note?: string
}

export interface DLTask {
  slot: string
  node: string
  state: string
  since: string
  digest: string
  err?: string
  taskId?: string
  desired?: string
  containerId?: string | null
  exitCode?: number
}

export interface DLWorkloadForensics {
  declaredRef: string
  resolvedDigest: string
  previousImage: string
  updateState: string
  updateMsg: string
  lastStart: string
  lastEnd: string
  rollback: boolean
  rollbackPhase?: string | null
  failures?: { task: string; node: string; reason: string }[]
}

/** One digest refresh run against a service, as data.js writes it; t is "YYYY-MM-DD HH:MM" UTC. */
export interface DLRefreshRun {
  t: string
  outcome: 'applied' | 'skipped' | 'failed' | 'partial' | 'timeout'
  actor: string
  oldDigest?: string
  newDigest?: string
  failureDetail?: string
}

export interface DLWorkload {
  id: string
  type: string
  status: string
  update: string
  image: string
  replicas: [number, number]
  nodes: string[]
  declared: string
  running: string
  remote?: string
  cpu: number
  mem: string
  lastAction: string
  flags: string[]
  logDriver?: string
  logsAvailable?: boolean
  compose?: string
  composeService?: string
  release?: DLRelease
  stale?: boolean
  lastSeen?: string
  health?: string
  forensics?: DLWorkloadForensics
  refreshHistory?: DLRefreshRun[]
  serviceId?: string
  stack?: string | null
  mode?: string
  constraints?: string[]
  ports?: { published: number; target: number; proto: string }[]
  networks?: string[]
  mounts?: { type: string; src: string; dest: string; ro: boolean }[]
  envNames?: string[]
  labels?: Record<string, string>
  configs?: string[]
  secrets?: string[]
  imageId?: string
  platform?: string
  created?: string
  pinKind?: string
  noShell?: boolean
  registryError?: string
}

export interface DLContainer {
  id: string
  workload: string
  owner: string
  node: string
  state: string
  image: string
  since: string
  err?: string
  shortId?: string
  fullId?: string
  name?: string
  health?: string | null
  restartCount?: number
  exitCode?: number | null
  oomKilled?: boolean
  desiredState?: string
  taskErr?: string | null
  taskId?: string | null
  slot?: string | null
  created?: string
  started?: string
  finished?: string | null
  imageId?: string
  repoDigests?: string[]
  platform?: string
  networks?: { name: string; ip: string }[]
  exposedPorts?: string[]
  publishedPorts?: { published: number; target: number; proto: string }[]
  mounts?: { type: string; src: string; dest: string; ro: boolean }[]
  entrypoint?: string
  command?: string
  workdir?: string
  cpuLimit?: string
  memLimit?: string
  cpuReservation?: string
  memReservation?: string
  labels?: Record<string, string>
  envNames?: string[]
  logDriver?: string
  logsAvailable?: boolean
  noShell?: boolean
  composeProject?: string | null
  composeService?: string | null
  engine?: string
}

export interface DLNetworkEntry {
  name: string
  driver: string
  scope: string
  attachable: boolean
  internal: boolean
  /** Null when the evidence cannot establish a count (data.js `evidence`). */
  usedBy: number | null
  removable: boolean
}

export interface DLVolumeEntry {
  name: string
  driver: string
  mountpoint: string
  usedBy: number | null
  lastUsed: string
  protected: boolean
  reclaim: boolean
}

export interface DLConfigEntry {
  name: string
  created: string
  usedBy: number | null
  labels: string[]
  removable: boolean
}

export interface DLSecretEntry {
  name: string
  created: string
  usedBy: number | null
  /** "key=value" strings, as configs carry them; absent on a secret the prototype labels nothing. */
  labels?: string[]
  removable: boolean
}

export interface DLImageEntry {
  ref: string
  registry: string
  /** The digest the node runs; always known locally. */
  running: string
  /** What the reference resolves to at the registry; "—" when the check was skipped or failed. */
  remote: string
  /** "4m ago", "failed 6m ago", or "not checked". */
  lastChecked: string
  /** Why the last check failed, as the registry answered. */
  checkError?: string
  size?: string
  platform?: string
  usedBy?: number
  update?: string
  policy?: string
  policySource?: 'label' | 'inferred' | 'config' | 'default'
  from?: string
  to?: string
  release?: DLRelease
}

export interface DLResources {
  networks: DLNetworkEntry[]
  volumes: DLVolumeEntry[]
  configs: DLConfigEntry[]
  secrets: DLSecretEntry[]
  images: DLImageEntry[]
}

export interface DLActivity {
  t: string
  actor: string
  action: string
  target: string
  // targetType is stated rather than guessed from the action name: "traefik" alone cannot say
  // whether it is a service or a container, and a resolver reading the action would have to be
  // taught every new one.
  targetType: string
  node: string
  trigger: string
  // result is the API's own vocabulary (success | failure | partial | indeterminate), so demo mode
  // can show a real failure and a real unresolved outcome rather than collapsing both to partial.
  result: string
  detail: string
  // outcome is the structured record the Detail column is rendered from. Shaped like the API's
  // AuditEvent.outcome; left unknown here because the union is defined by the generated types and
  // the fixtures are plain data.
  outcome?: unknown
  /** A job.run event's run, "<maintenance fixture id>:<history index>". */
  runId?: string
}

// DLTimelineEntry is one row of a workload's event timeline. text is what the design-system kit
// renders; the audit-lane rows also carry the structured fields the product's endpoint returns, so
// demo mode exercises the real client-side formatter.
export interface DLTimelineEntry {
  t: string
  kind: string
  src: string
  text: string
  action?: string
  summary?: string
  node?: string
  result?: string
  outcome?: unknown
}

export interface DLLogLine {
  t: string
  lvl: string
  msg: string
}

export interface DLMaintenanceTarget {
  target: string
  node: string
  result: string
  detail: string
}

export interface DLMaintenanceHistoryEntry {
  at: string
  age?: string
  trigger: string
  outcome: string
  duration: string
  summary: string
  detail: string
  targets: DLMaintenanceTarget[]
  more?: string
}

export interface DLMaintenanceDryRun {
  summary: string
  wouldLabel: string
  rows: DLMaintenanceTarget[]
  more?: string
  notes: string[]
}

export interface DLMaintenanceJob {
  id: string
  category: string
  name: string
  schedule: string
  cron: string
  scope: string
  nodes: string[]
  enabled: boolean
  next: string
  nextAt: string
  source: string
  createdBy?: string
  created?: string
  configSource?: string
  registryAuth?: { target: string; registry: string; error: string }
  policy?: { until: string; volumes: boolean; allImages: boolean }
  history: DLMaintenanceHistoryEntry[]
  dryRun?: DLMaintenanceDryRun
}

export interface DLMaintenanceRun {
  t: string
  jobId: string
  job: string
  outcome: string
  detail: string
  duration: string
}

export interface DLDataset {
  nodes: DLNode[]
  agents: DLAgent[]
  workloads: DLWorkload[]
  tasks: Record<string, DLTask[]>
  containers: DLContainer[]
  resources: DLResources
  timeline: Record<string, DLTimelineEntry[]>
  maintenance: DLMaintenanceJob[]
  maintenanceRuns: DLMaintenanceRun[]
  activity: DLActivity[]
  logLines: DLLogLine[]
  shells: string[]
  /** The workloads that declare a resource, the one derivation data.js reads counts and safety off. */
  consumersOf: (kind: 'network' | 'volume' | 'config' | 'secret' | 'image', name: string) => { w: DLWorkload; how: string }[]
}

function loadDataset(): DLDataset {
  const body = (rawDataJs as string).replace('window.DL =', 'return ')
  return new Function(body)() as DLDataset
}

export const DL: DLDataset = loadDataset()
