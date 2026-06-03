// Ingests docs/design_system/ui_kits/console/data.js as a typed ES module.
// The source file is a browser IIFE; we eval it in isolation via new Function
// so data.js remains the single source of truth with no duplication.
// `virtual:demo-data` is provided by the demoDataPlugin in vite.config.ts.

import rawDataJs from 'virtual:demo-data'

export interface DLNode {
  id: string
  role: string
  swarm: string
  agent: string
  lastSeen: string
  cpu: number
  mem: number
  services: number
  containers: number
  leader: boolean
  addr: string
  engine: string
  disk: { total: string; used: string; reclaimable: string }
  prune: Record<string, unknown> | null
  note?: string
}

export interface DLTask {
  slot: string
  node: string
  state: string
  since: string
  digest: string
  err?: string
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
  releases?: string[]
  major?: [string, string]
  stale?: boolean
  lastSeen?: string
  health?: string
  forensics?: unknown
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
}

export interface DLNetworkEntry {
  name: string
  driver: string
  scope: string
  attachable: boolean
  internal: boolean
  usedBy: number
  removable: boolean
}

export interface DLVolumeEntry {
  name: string
  driver: string
  mountpoint: string
  usedBy: number
  lastUsed: string
  protected: boolean
  reclaim: boolean
}

export interface DLConfigEntry {
  name: string
  created: string
  usedBy: number
  labels: string[]
  removable: boolean
}

export interface DLSecretEntry {
  name: string
  created: string
  usedBy: number
  removable: boolean
}

export interface DLResources {
  networks: DLNetworkEntry[]
  volumes: DLVolumeEntry[]
  configs: DLConfigEntry[]
  secrets: DLSecretEntry[]
  images: unknown[]
}

export interface DLActivity {
  t: string
  actor: string
  action: string
  target: string
  node: string
  trigger: string
  result: string
  detail: string
}

export interface DLLogLine {
  t: string
  lvl: string
  msg: string
}

export interface DLDataset {
  nodes: DLNode[]
  workloads: DLWorkload[]
  tasks: Record<string, DLTask[]>
  containers: DLContainer[]
  resources: DLResources
  timeline: Record<string, unknown[]>
  maintenance: unknown[]
  maintenanceRuns: unknown[]
  activity: DLActivity[]
  logLines: DLLogLine[]
  shells: string[]
}

function loadDataset(): DLDataset {
  const body = (rawDataJs as string).replace('window.DL =', 'return ')
  return new Function(body)() as DLDataset
}

export const DL: DLDataset = loadDataset()
