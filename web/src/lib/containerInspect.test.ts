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
import {
  type Inspect,
  inspectEnvNames,
  inspectLogDriver,
  inspectMounts,
  inspectNetworks,
  inspectPath,
  inspectPorts,
  serviceConfigNames,
  serviceConstraints,
  serviceEnvNames,
  serviceLogDriver,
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
      Networks: [{ Target: 'frontend' }, {}],
    },
    EndpointSpec: { Ports: [{ PublishedPort: 8080, TargetPort: 80, Protocol: 'tcp' }] },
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
    expect(serviceNetworks(serviceInspect)).toEqual([{ name: 'frontend', ip: undefined }, { name: '—', ip: undefined }])
    expect(serviceConfigNames(serviceInspect)).toEqual(['app.yaml', 'fallback-config', '?'])
    expect(serviceSecretNames(serviceInspect)).toEqual(['db-pass', 'api-key'])
  })

  it('reads nothing from a missing document', () => {
    expect(serviceEnvNames(undefined)).toEqual([])
    expect(serviceConstraints(null)).toEqual([])
    expect(serviceLogDriver(undefined)).toBeNull()
    expect(serviceMounts(undefined)).toEqual([])
    expect(servicePorts(undefined)).toEqual([])
    expect(serviceNetworks(undefined)).toEqual([])
    expect(serviceConfigNames(undefined)).toEqual([])
    expect(serviceSecretNames(undefined)).toEqual([])
  })
})

/**
 * The same container, inspected by a Docker 29 daemon at API 1.47 and at API 1.56. The agent passes
 * the document through untouched, so which one the console receives depends on the version the
 * agent negotiated: 1.47 against Docker 27, up to 1.56 against Docker 29 once the agent speaks it.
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
  ['HostConfig', 'CpuQuota'],
  ['HostConfig', 'CpuPeriod'],
  ['HostConfig', 'Memory'],
  ['RepoDigests'],
  ['Os'],
  ['Architecture'],
]

function containerFacts(inspect: Inspect) {
  return {
    env: inspectEnvNames(inspect),
    mounts: inspectMounts(inspect),
    networks: inspectNetworks(inspect),
    ports: inspectPorts(inspect),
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
  })

  // A known gap, not a contract: useContainerInspectFacts reads repo digests and the platform from
  // the container inspect, but those are image-inspect fields that a container inspect has never
  // carried at either version, so both facts are empty against every real engine (docs/STATUS.md,
  // "Container page repo digests and platform"). The migration neither causes nor changes that.
  // When the page reads them from somewhere that has them, this test is the one to delete.
  it.each(Object.keys(shapes))('known gap: a container inspect carries no image-only fields at %s', (version) => {
    const facts = containerFacts(shapes[version])

    expect(facts.paths['RepoDigests']).toBeUndefined()
    expect(facts.paths['Os']).toBeUndefined()
    expect(facts.paths['Architecture']).toBeUndefined()
  })
})
