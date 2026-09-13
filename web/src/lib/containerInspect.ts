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
  published: number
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

/** Published ports, from the host bindings — an exposed-but-unpublished port is not reachable. */
export function inspectPorts(inspect: Inspect): InspectPort[] {
  const bindings = inspectPath<Record<string, unknown>>(inspect, ['HostConfig', 'PortBindings']) ?? {}

  return Object.entries(bindings).flatMap(([portProto, binds]) => {
    const [targetStr, proto] = portProto.split('/')
    const target = parseInt(targetStr, 10)
    const bindArr = binds as Array<Record<string, string>> | null
    if (!bindArr) return []

    return bindArr.map((bind) => ({ published: parseInt(bind['HostPort'], 10), target, proto }))
  })
}

export function inspectLogDriver(inspect: Inspect): string | null {
  return inspectPath<string>(inspect, ['HostConfig', 'LogConfig', 'Type']) ?? null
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

export function serviceConstraints(inspect: Inspect): string[] {
  const constraints = inspectPath<string[]>(inspect, ['Spec', 'TaskTemplate', 'Placement', 'Constraints'])

  return Array.isArray(constraints) ? constraints : []
}

export function serviceLogDriver(inspect: Inspect): string | null {
  return inspectPath<string>(inspect, ['Spec', 'TaskTemplate', 'LogDriver', 'Name']) ?? null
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

/** The networks the service's tasks attach to, by the name or id the spec targets. */
export function serviceNetworks(inspect: Inspect): InspectNetwork[] {
  const nets = inspectPath<unknown[]>(inspect, ['Spec', 'TaskTemplate', 'Networks']) ?? []

  return nets.map((net) => {
    const obj = net as Record<string, unknown>

    return { name: obj['Target'] as string ?? '—', ip: undefined }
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
