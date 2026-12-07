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

import { describe, expect, it } from 'vitest'
import preNetworkCleanup from '@/test/container-inspect-api-1.47.json'
import postNetworkCleanup from '@/test/container-inspect-api-1.56.json'
import ephemeralRunning from '@/test/container-inspect-ephemeral-running.json'
import ephemeralStopped from '@/test/container-inspect-ephemeral-stopped.json'
import {
  type Inspect,
  inspectCpuLimit,
  inspectEnvNames,
  inspectExposedPorts,
  inspectLogDriver,
  inspectLogReadable,
  inspectMounts,
  inspectNetworks,
  inspectPath,
  inspectPorts,
  serviceConfigNames,
  serviceConstraints,
  serviceCpuReservation,
  serviceEnvNames,
  serviceLogDriver,
  serviceLogReadable,
  serviceMounts,
  serviceNetworks,
  servicePorts,
  serviceSecretNames,
} from './containerInspect'

const serviceInspect = {
  Spec: {
    TaskTemplate: {
      ContainerSpec: {
        Env: ['TOKEN=secret', 'MODE=prod'],
        Mounts: [{ Type: 'volume', Source: 'data', Target: '/data', ReadOnly: true }, { Type: 'bind', Source: '/etc', Target: '/cfg' }],
        Configs: [{ File: { Name: 'app.yaml' }, ConfigName: 'app-config' }, { ConfigName: 'fallback-config' }, {}],
        Secrets: [{ File: { Name: 'db-pass' }, SecretName: 'db' }, { SecretName: 'api-key' }],
      },
      Placement: { Constraints: ['node.role==manager'] },
      LogDriver: { Name: 'json-file' },
      // The daemon stores a network attachment by id, whatever the stack file named it.
      Networks: [{ Target: 'net-frontend-id' }, { Target: 'net-unlisted-id' }, {}],
    },
    EndpointSpec: { Ports: [{ PublishedPort: 8080, TargetPort: 80, Protocol: 'tcp' }] },
  },
  Endpoint: {
    VirtualIPs: [{ NetworkID: 'net-ingress-id', Addr: '10.0.0.7/24' }, { NetworkID: 'net-frontend-id', Addr: '10.0.1.4/24' }],
  },
}

describe('containerInspect service branch', () => {
  it('reads the runtime facts from the service spec', () => {
    expect(serviceEnvNames(serviceInspect)).toEqual(['TOKEN', 'MODE'])
    expect(serviceConstraints(serviceInspect)).toEqual(['node.role==manager'])
    expect(serviceLogDriver(serviceInspect)).toBe('json-file')
    expect(serviceMounts(serviceInspect)).toEqual([
      { type: 'volume', src: 'data', dest: '/data', ro: true },
      { type: 'bind', src: '/etc', dest: '/cfg', ro: false },
    ])
    expect(servicePorts(serviceInspect)).toEqual([{ published: 8080, target: 80, proto: 'tcp' }])
    expect(serviceNetworks(serviceInspect, new Map([['net-frontend-id', 'frontend']]))).toEqual([
      { name: 'frontend', ip: '10.0.1.4' },
      { name: 'net-unlisted-id', ip: undefined },
      { name: '—', ip: undefined },
    ])
    expect(serviceConfigNames(serviceInspect)).toEqual(['app.yaml', 'fallback-config', '?'])
    expect(serviceSecretNames(serviceInspect)).toEqual(['db-pass', 'api-key'])
  })

  // The controller hands out every inspect with its environment values redacted. The names are
  // what the console shows, and they come through whole.
  it('reads the names from a redacted environment', () => {
    const redacted = { Spec: { TaskTemplate: { ContainerSpec: { Env: ['TOKEN=[redacted]', 'MODE=[redacted]', 'BARE'] } } } }
    expect(serviceEnvNames(redacted)).toEqual(['TOKEN', 'MODE', 'BARE'])
    expect(inspectEnvNames({ Config: { Env: ['API_KEY=[redacted]'] } })).toEqual(['API_KEY'])
  })

  it('reads nothing from a missing document', () => {
    expect(serviceEnvNames(undefined)).toEqual([])
    expect(serviceConstraints(null)).toEqual([])
    expect(serviceLogDriver(undefined)).toBeNull()
    expect(serviceMounts(undefined)).toEqual([])
    expect(servicePorts(undefined)).toEqual([])
    expect(serviceNetworks(undefined)).toEqual([])
    // Before the network list arrives, each network reads as its id rather than as nothing.
    expect(serviceNetworks(serviceInspect).map(net => net.name)).toEqual(['net-frontend-id', 'net-unlisted-id', '—'])
    expect(serviceConfigNames(undefined)).toEqual([])
    expect(serviceSecretNames(undefined)).toEqual([])
  })
})

/**
 * The same container, inspected by a Docker 29 daemon at API 1.47 and at API 1.56. The agent passes
 * the document through untouched and the controller only redacts values in it, so which shape the
 * console receives depends on the version the agent negotiated: 1.47 against Docker 27, up to 1.56
 * against Docker 29 once the agent speaks it.
 *
 * API 1.52 dropped the deprecated top-level NetworkSettings addresses (IPAddress, Gateway,
 * MacAddress and the rest) and stopped sending an empty Config.OnBuild; the image-side omissions of
 * that release are in the image inspect, which none of these readers touches. Every reader here,
 * and every path useContainerInspectFacts reads, must answer the same for both documents.
 *
 * The service branch has no such pair: the same daemon answered a service inspect byte for byte
 * the same at both versions, SwapBytes and MemorySwappiness included, so there is no second shape
 * to read.
 */
const shapes: Record<string, Inspect> = {
  'API 1.47': preNetworkCleanup as Inspect,
  'API 1.56': postNetworkCleanup as Inspect,
}

/** The paths useContainerInspectFacts reads directly, beyond the readers above. */
const factPaths = [
  ['Config', 'WorkingDir'],
  ['Config', 'Entrypoint'],
  ['Config', 'Cmd'],
  ['HostConfig', 'NanoCpus'],
  ['HostConfig', 'Memory'],
]

function containerFacts(inspect: Inspect) {
  return {
    env: inspectEnvNames(inspect),
    mounts: inspectMounts(inspect),
    networks: inspectNetworks(inspect),
    ports: inspectPorts(inspect),
    cpuLimit: inspectCpuLimit(inspect),
    logDriver: inspectLogDriver(inspect),
    paths: Object.fromEntries(factPaths.map((path) => [path.join('.'), inspectPath(inspect, path)])),
  }
}

describe('containerInspect across Engine API versions', () => {
  it('reads the same facts from the document before and after API 1.52', () => {
    expect(containerFacts(shapes['API 1.56'])).toEqual(containerFacts(shapes['API 1.47']))
  })

  it.each(Object.keys(shapes))('reads what the container declared at %s', (version) => {
    const facts = containerFacts(shapes[version])

    expect(facts.env).toEqual(['A', 'SECRET', 'PATH'])
    expect(facts.mounts).toEqual(
      expect.arrayContaining([
        { type: 'volume', src: expect.any(String), dest: '/data', ro: false },
        { type: 'bind', src: '/tmp', dest: '/host', ro: true },
      ]),
    )
    expect(facts.networks).toEqual(
      expect.arrayContaining([
        { name: 'bridge', ip: expect.stringMatching(/^\d+\.\d+\.\d+\.\d+$/) },
        { name: 'ks_bridge', ip: expect.stringMatching(/^\d+\.\d+\.\d+\.\d+$/) },
      ]),
    )
    expect(facts.ports).toEqual(
      expect.arrayContaining([
        { published: 8080, target: 80, proto: 'tcp' },
        { published: 5353, target: 53, proto: 'udp' },
      ]),
    )
    expect(facts.logDriver).toBe('json-file')
    expect(facts.paths['Config.WorkingDir']).toBe('/srv')
    expect(facts.paths['Config.Entrypoint']).toEqual(['/bin/sh'])
    expect(facts.paths['HostConfig.Memory']).toBe(134217728)
    // Started with --cpus 0.5, which the daemon stores as NanoCpus with the quota left at zero.
    expect(facts.cpuLimit).toBe(0.5)
  })

  // Docker lists the 0.0.0.0 and :: bindings of one publish separately, and both documents carry
  // both for 8080: one port to the reader, so one row.
  it.each(Object.keys(shapes))('reads each published port once at %s', (version) => {
    expect(inspectPorts(shapes[version])).toEqual([
      { published: 5353, target: 53, proto: 'udp' },
      { published: 8080, target: 80, proto: 'tcp' },
    ])
  })
})

/**
 * One container started with "-p 80 -p 127.0.0.1::53/udp --expose 9000" on a Docker 29 daemon,
 * inspected while running and again after docker stop. Neither publish names a host port, so the
 * configured bindings carry an empty HostPort and only the running document's runtime map says
 * which port the daemon picked.
 */
describe('inspectPorts with ephemeral publishes', () => {
  it('shows the host ports actually bound while the container runs', () => {
    const ports = inspectPorts(ephemeralRunning as Inspect)

    // The daemon picked 32768 for both publishes when the fixture was captured.
    expect(ports).toEqual([
      { published: 32768, target: 53, proto: 'udp' },
      { published: 32768, target: 80, proto: 'tcp' },
    ])
    expect(ports.some((port) => Number.isNaN(port.published))).toBe(false)
    expect(ports.some((port) => port.target === 9000)).toBe(false)
  })

  it('shows no host port for a stopped container, whose bindings are not yet chosen', () => {
    expect(inspectPorts(ephemeralStopped as Inspect)).toEqual([
      { published: null, target: 53, proto: 'udp' },
      { published: null, target: 80, proto: 'tcp' },
    ])
  })
})

describe('inspectPorts parsing', () => {
  const withBinding = (key: string, hostPort: string): Inspect => ({
    HostConfig: { PortBindings: { [key]: [{ HostIp: '', HostPort: hostPort }] } },
  })

  it.each([
    ['', null],
    ['abc', null],
    ['8000-8010', null],
    ['0', null],
    ['70000', null],
    ['8080', 8080],
  ])('reads HostPort %j as %j', (hostPort, published) => {
    expect(inspectPorts(withBinding('80/tcp', hostPort))).toEqual([{ published, target: 80, proto: 'tcp' }])
  })

  it.each(['x/tcp', '80-81/tcp', ''])('skips the malformed key %j', (key) => {
    expect(inspectPorts(withBinding(key, '8080'))).toEqual([])
  })

  it('keeps a key with no protocol', () => {
    expect(inspectPorts(withBinding('80', '8080'))).toEqual([{ published: 8080, target: 80, proto: undefined }])
  })

  it('skips an exposed port whose runtime binding is null', () => {
    const inspect: Inspect = {
      NetworkSettings: { Ports: { '9000/tcp': null, '80/tcp': [{ HostIp: '0.0.0.0', HostPort: '32768' }] } },
    }

    expect(inspectPorts(inspect)).toEqual([{ published: 32768, target: 80, proto: 'tcp' }])
  })
})

// Dual logging: a forwarding driver reads back from the engine's local cache unless the
// cache-disabled option turns it off; none keeps nothing.
describe('log readability', () => {
  const container = (Type: string, Config?: Record<string, string>) => ({ HostConfig: { LogConfig: { Type, Config } } }) as Inspect

  it('reads native and cached forwarding drivers back', () => {
    expect(inspectLogReadable(container('json-file'))).toBe(true)
    expect(inspectLogReadable(container('fluentd', { 'fluentd-address': '[redacted]' }))).toBe(true)
    expect(inspectLogReadable(container('syslog', { 'cache-disabled': 'false' }))).toBe(true)
  })

  it('refuses none and a disabled cache, in any spelling Go reads as true', () => {
    expect(inspectLogReadable(container('none'))).toBe(false)
    expect(inspectLogReadable(container('fluentd', { 'cache-disabled': 'true' }))).toBe(false)
    expect(inspectLogReadable(container('gelf', { 'cache-disabled': '1' }))).toBe(false)
  })

  it('leaves the cache option to the forwarding drivers it applies to', () => {
    expect(inspectLogReadable(container('local', { 'cache-disabled': 'true' }))).toBe(true)
  })

  // A plugin may read its own logs back whatever the cache (Loki's does): only the read can tell.
  it('leaves a plugin with its cache disabled unknown', () => {
    expect(inspectLogReadable(container('loki', { 'cache-disabled': 'true' }))).toBeNull()
    expect(inspectLogReadable(container('loki'))).toBe(true)
  })

  it('knows nothing without a driver, as a service on the node default', () => {
    expect(inspectLogReadable({} as Inspect)).toBeNull()
    expect(serviceLogReadable({ Spec: { TaskTemplate: {} } } as Inspect)).toBeNull()
  })

  it('reads a service\'s explicit driver options', () => {
    const service = (Options: Record<string, string>) => ({ Spec: { TaskTemplate: { LogDriver: { Name: 'fluentd', Options } } } }) as Inspect

    expect(serviceLogReadable(service({}))).toBe(true)
    expect(serviceLogReadable(service({ 'cache-disabled': 'True' }))).toBe(false)
  })
})

describe('inspectCpuLimit', () => {
  const hostConfig = (fields: Record<string, number>): Inspect => ({ HostConfig: fields })

  it('reads a quota over its period', () => {
    expect(inspectCpuLimit(hostConfig({ NanoCpus: 0, CpuQuota: 50000, CpuPeriod: 100000 }))).toBe(0.5)
  })

  it('reads a quota set without a period against the default period', () => {
    expect(inspectCpuLimit(hostConfig({ NanoCpus: 0, CpuQuota: 50000, CpuPeriod: 0 }))).toBe(0.5)
  })

  it('reads no limit when nothing is set', () => {
    expect(inspectCpuLimit(hostConfig({ NanoCpus: 0, CpuQuota: 0, CpuPeriod: 0 }))).toBeNull()
    expect(inspectCpuLimit(undefined)).toBeNull()
  })
})

describe('inspectExposedPorts', () => {
  it('lists each declared port/proto, published or not', () => {
    expect(inspectExposedPorts({ Config: { ExposedPorts: { '8096/tcp': {}, '1900/udp': {} } } })).toEqual(['8096/tcp', '1900/udp'])
  })

  it('reads none when the image exposes nothing', () => {
    expect(inspectExposedPorts({ Config: {} })).toEqual([])
    expect(inspectExposedPorts(undefined)).toEqual([])
  })
})

describe('serviceCpuReservation', () => {
  it('reads the service spec\'s reservation in cores', () => {
    const inspect = { Spec: { TaskTemplate: { Resources: { Reservations: { NanoCPUs: 250_000_000 } } } } }

    expect(serviceCpuReservation(inspect)).toBe(0.25)
  })

  it('reads none when the service reserves nothing', () => {
    expect(serviceCpuReservation({ Spec: { TaskTemplate: { Resources: {} } } })).toBeNull()
    expect(serviceCpuReservation(undefined)).toBeNull()
  })
})
