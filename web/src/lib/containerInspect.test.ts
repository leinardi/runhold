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
import {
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
