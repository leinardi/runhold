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

/**
 * Readers for an inspect payload: a container's, and (in the service branch at the end) a Swarm
 * service's.
 *
 * Both Container Detail and the container-backed Workload Detail render the same runtime facts out
 * of the same Docker document, and two copies of these accessors would be two chances to read a
 * field differently — the shapes here are Docker's, not Runhold's, so a divergence would look like
 * a data difference rather than a bug.
 */

export type Inspect = Record<string, unknown> | null | undefined

export interface InspectMount {
  type?: string | undefined
  src?: string | undefined
  dest?: string | undefined
  ro: boolean
}

export interface InspectNetwork {
  name: string
  ip?: string | null | undefined
}

export interface InspectPort {
  /** The host port, or null when none is bound yet (an ephemeral publish on a stopped container). */
  published: number | null
  target: number
  proto?: string | undefined
}

/** inspectPath walks a key path, returning undefined the moment the document diverges from it. */
export function inspectPath<T>(inspect: Inspect, path: string[]): T | undefined {
  if (!inspect) return undefined

  let cur: unknown = inspect
  for (const key of path) {
    if (cur == null || typeof cur !== 'object') return undefined
    cur = (cur as Record<string, unknown>)[key]
  }

  return cur as T
}

/**
 * Environment variable NAMES only. The values are deliberately dropped here rather than at the
 * render site: a container's environment routinely holds credentials, and the safe half of each
 * entry is the only half that ever leaves this function.
 */
export function inspectEnvNames(inspect: Inspect): string[] {
  const env = inspectPath<string[]>(inspect, ['Config', 'Env'])
  if (!Array.isArray(env)) return []

  return env.map((entry) => entry.split('=')[0]).filter(Boolean)
}

export function inspectMounts(inspect: Inspect): InspectMount[] {
  const mounts = inspectPath<unknown[]>(inspect, ['Mounts']) ?? []

  return mounts.map((mount) => {
    const obj = mount as Record<string, unknown>

    return {
      type: obj['Type'] as string | undefined,
      src: obj['Source'] as string | undefined,
      dest: obj['Destination'] as string | undefined,
      // Docker reports writability, not read-onlyness, and omits RW on some drivers. An absent RW
      // reads as writable, which is what the daemon defaults to.
      ro: !((obj['RW'] as boolean | undefined) ?? true),
    }
  })
}

export function inspectNetworks(inspect: Inspect): InspectNetwork[] {
  const nets = inspectPath<Record<string, unknown>>(inspect, ['NetworkSettings', 'Networks']) ?? {}

  return Object.entries(nets).map(([name, info]) => ({
    name,
    ip: (info as Record<string, unknown>)['IPAddress'] as string | null | undefined,
  }))
}

const MAX_PORT = 65535

/**
 * A port number exactly as Docker writes it, or null. Strict on purpose: parseInt reads "8000-8010"
 * as 8000 and "" as NaN, and either would put a port on screen that nothing is listening on.
 */
function parsePort(raw: unknown): number | null {
  if (typeof raw !== 'string' || !/^\d+$/.test(raw)) return null
  const port = Number(raw)

  return port >= 1 && port <= MAX_PORT ? port : null
}

/** A "<port>/<proto>" binding key; null for one whose port is not a single valid port. */
function parsePortKey(key: string): { target: number; proto: string | undefined } | null {
  const [targetStr, proto, ...rest] = key.split('/')
  const target = parsePort(targetStr)
  if (target === null || rest.length > 0) return null

  return { target, proto: proto || undefined }
}

/**
 * Rows from one binding map, keyed "<port>/<proto>" as Docker keys both of them. A key whose value is
 * null is exposed but not published, and one whose port does not parse has no target to show, so
 * neither makes a row. Docker lists the 0.0.0.0 and :: bindings of one publish separately; they are
 * one port to the reader, so a repeated (published, target, proto) is dropped.
 */
function bindingRows(bindings: Record<string, unknown> | undefined): InspectPort[] {
  const rows: InspectPort[] = []
  const seen = new Set<string>()

  for (const [key, binds] of Object.entries(bindings ?? {})) {
    const parsed = parsePortKey(key)
    if (!parsed || !Array.isArray(binds)) continue

    for (const bind of binds as Array<Record<string, unknown> | null>) {
      const published = parsePort(bind?.['HostPort'])
      const identity = `${published}|${parsed.target}|${parsed.proto}`
      if (seen.has(identity)) continue
      seen.add(identity)
      rows.push({ published, ...parsed })
    }
  }

  return rows
}

/**
 * Published ports — an exposed-but-unpublished port is not reachable, so it is not one.
 *
 * The runtime map comes first because it holds the host ports actually bound: an ephemeral "-p 80"
 * and a "-P" publish-all only get a port number there, and "-P" has no configured binding at all.
 * A stopped container has no runtime bindings, so its configured ones are read instead; an ephemeral
 * one has no host port until the container starts, and shows none.
 */
export function inspectPorts(inspect: Inspect): InspectPort[] {
  const runtime = bindingRows(inspectPath<Record<string, unknown>>(inspect, ['NetworkSettings', 'Ports']))
  if (runtime.length > 0) return runtime

  return bindingRows(inspectPath<Record<string, unknown>>(inspect, ['HostConfig', 'PortBindings']))
}

/** Docker's default CFS period, used when a quota is set without one. */
const DEFAULT_CPU_PERIOD = 100000

const NANO_CPUS_PER_CPU = 1e9

/**
 * The container's CPU limit in cores, or null when it has none.
 *
 * "--cpus" (and Compose's cpus) is stored as NanoCpus, leaving CpuQuota at zero, so a reader of the
 * quota alone shows no limit for the most common way of setting one. The quota is the older form,
 * set with "--cpu-quota" and optionally "--cpu-period"; the daemon refuses both forms at once.
 */
export function inspectCpuLimit(inspect: Inspect): number | null {
  const nanoCpus = inspectPath<number>(inspect, ['HostConfig', 'NanoCpus'])
  if (nanoCpus && nanoCpus > 0) return nanoCpus / NANO_CPUS_PER_CPU

  const quota = inspectPath<number>(inspect, ['HostConfig', 'CpuQuota'])
  if (!quota || quota <= 0) return null

  return quota / (inspectPath<number>(inspect, ['HostConfig', 'CpuPeriod']) || DEFAULT_CPU_PERIOD)
}

/** The ports the image or the run declares with EXPOSE ("8096/tcp"), published or not. */
export function inspectExposedPorts(inspect: Inspect): string[] {
  const exposed = inspectPath<Record<string, unknown>>(inspect, ['Config', 'ExposedPorts'])

  return exposed ? Object.keys(exposed) : []
}

export function inspectLogDriver(inspect: Inspect): string | null {
  return inspectPath<string>(inspect, ['HostConfig', 'LogConfig', 'Type']) ?? null
}

// The engine's built-in drivers that forward logs and cannot read them back themselves.
const FORWARDING_LOG_DRIVERS = ['awslogs', 'etwlogs', 'fluentd', 'gcplogs', 'gelf', 'logentries', 'splunk', 'syslog']
// Go's strconv.ParseBool true spellings, which the engine reads `cache-disabled` with.
const TRUE_SPELLINGS = ['1', 't', 'T', 'TRUE', 'true', 'True']

/**
 * Whether the Docker API reads a driver's logs back, or null when only the read can tell. Since
 * Engine 20.10 the engine writes a local dual-logging cache, which the API reads, for every driver
 * that cannot read logs itself, unless its `cache-disabled` option turns that off; `none` keeps
 * nothing. A plugin with its cache disabled may still read its own logs back (Loki's does), which
 * only the engine knows. A refusal the options cannot show (a cache disabled daemon-wide, an older
 * engine) still ends the Logs stream as unsupported, in the daemon's words.
 */
export function logDriverReadable(driver: string | null | undefined, options?: Record<string, string> | null): boolean | null {
  if (!driver) return null
  if (driver === 'none') return false
  const cacheDisabled = options?.['cache-disabled']
  if (cacheDisabled === undefined || !TRUE_SPELLINGS.includes(cacheDisabled)) return true
  if (FORWARDING_LOG_DRIVERS.includes(driver)) return false

  return ['json-file', 'journald', 'local'].includes(driver) ? true : null
}

export function inspectLogReadable(inspect: Inspect): boolean | null {
  return logDriverReadable(inspectLogDriver(inspect), inspectPath<Record<string, string>>(inspect, ['HostConfig', 'LogConfig', 'Config']))
}

// Swarm service branch. A container-backed workload reads the container document above; a Swarm
// workload reads its service's inspect document, whose runtime facts live under the service spec
// and are shaped differently: mounts name Target and ReadOnly rather than Destination and RW, ports
// come from the endpoint spec rather than host bindings, and networks carry no address.

/** A port as a service's endpoint spec declares it; Docker omits any field it has no value for. */
interface ServicePort {
  published?: number | undefined
  target?: number | undefined
  proto?: string | undefined
}

/** Environment variable NAMES only, from the service's container spec — see inspectEnvNames. */
export function serviceEnvNames(inspect: Inspect): string[] {
  const env = inspectPath<string[]>(inspect, ['Spec', 'TaskTemplate', 'ContainerSpec', 'Env'])
  if (!Array.isArray(env)) return []

  return env.map((entry) => entry.split('=')[0]).filter(Boolean)
}

/**
 * A Swarm service's CPU reservation in cores. It is a scheduling guarantee Docker keeps on the
 * service spec and never writes into a task container's HostConfig, so a container's own inspect
 * cannot answer it.
 */
export function serviceCpuReservation(inspect: Inspect): number | null {
  const nanoCpus = inspectPath<number>(inspect, ['Spec', 'TaskTemplate', 'Resources', 'Reservations', 'NanoCPUs'])

  return nanoCpus && nanoCpus > 0 ? nanoCpus / NANO_CPUS_PER_CPU : null
}

export function serviceConstraints(inspect: Inspect): string[] {
  const constraints = inspectPath<string[]>(inspect, ['Spec', 'TaskTemplate', 'Placement', 'Constraints'])

  return Array.isArray(constraints) ? constraints : []
}

export function serviceLogDriver(inspect: Inspect): string | null {
  return inspectPath<string>(inspect, ['Spec', 'TaskTemplate', 'LogDriver', 'Name']) ?? null
}

/** A service's explicit driver, read as logDriverReadable reads it; null leaves each node's default. */
export function serviceLogReadable(inspect: Inspect): boolean | null {
  return logDriverReadable(serviceLogDriver(inspect), inspectPath<Record<string, string>>(inspect, ['Spec', 'TaskTemplate', 'LogDriver', 'Options']))
}

export function serviceMounts(inspect: Inspect): InspectMount[] {
  const mounts = inspectPath<unknown[]>(inspect, ['Spec', 'TaskTemplate', 'ContainerSpec', 'Mounts']) ?? []

  // fallow-ignore-next-line complexity
  return mounts.map((mount) => {
    const obj = mount as Record<string, unknown>

    return {
      type: obj['Type'] as string | undefined,
      src: obj['Source'] as string | undefined,
      dest: obj['Target'] as string | undefined,
      ro: !!(obj['ReadOnly'] as boolean | undefined),
    }
  })
}

export function servicePorts(inspect: Inspect): ServicePort[] {
  const ports = inspectPath<unknown[]>(inspect, ['Spec', 'EndpointSpec', 'Ports']) ?? []

  // fallow-ignore-next-line complexity
  return ports.map((port) => {
    const obj = port as Record<string, unknown>

    return {
      published: obj['PublishedPort'] as number | undefined,
      target: obj['TargetPort'] as number | undefined,
      proto: obj['Protocol'] as string | undefined,
    }
  })
}

/**
 * The networks the service's tasks attach to. The daemon stores each Target as a network id, so the
 * name comes from nameById (the network list) and the id stands in for a network not listed there.
 * The address is the service's virtual IP on that network, without its prefix length.
 */
export function serviceNetworks(inspect: Inspect, nameById: ReadonlyMap<string, string> = new Map()): InspectNetwork[] {
  const nets = inspectPath<unknown[]>(inspect, ['Spec', 'TaskTemplate', 'Networks']) ?? []
  const vips = inspectPath<unknown[]>(inspect, ['Endpoint', 'VirtualIPs']) ?? []
  const vipById = new Map(vips.map((vip) => {
    const obj = vip as Record<string, unknown>

    return [obj['NetworkID'] as string | undefined, (obj['Addr'] as string | undefined)?.split('/')[0]]
  }))

  return nets.map((net) => {
    const target = (net as Record<string, unknown>)['Target'] as string | undefined
    if (!target) return { name: '—', ip: undefined }

    return { name: nameById.get(target) ?? target, ip: vipById.get(target) }
  })
}

// Config and secret references share one shape: the file name they mount as, else the object name.
// fallow-ignore-next-line complexity
function referenceNames(inspect: Inspect, field: 'Configs' | 'Secrets', nameKey: 'ConfigName' | 'SecretName'): string[] {
  const refs = inspectPath<unknown[]>(inspect, ['Spec', 'TaskTemplate', 'ContainerSpec', field]) ?? []

  return refs.map((ref) => {
    const obj = ref as Record<string, unknown>
    const file = obj['File'] as Record<string, unknown> | undefined
    const name = obj[nameKey] as string | undefined

    return file?.['Name'] as string | undefined ?? name ?? '?'
  })
}

/** Config names only — a config's content never leaves the controller. */
export function serviceConfigNames(inspect: Inspect): string[] {
  return referenceNames(inspect, 'Configs', 'ConfigName')
}

/** Secret names only — a secret's value never leaves the controller. */
export function serviceSecretNames(inspect: Inspect): string[] {
  return referenceNames(inspect, 'Secrets', 'SecretName')
}
