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
 * Readers for a container inspect payload.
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
