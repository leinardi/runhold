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

import { describe, it, expect } from 'vitest'
import { agentReadKeys } from './agentReads'
import { serviceKeys } from './services'
import { containerKeys } from './containers'
import { workloadKeys } from './workloads'
import { nodeKeys } from './nodes'
import { configKeys, networkKeys, secretKeys } from './swarmResources'
import { volumeKeys } from './volumes'
import { imageKeys } from './images'

// Every key a component can build from agentReadKeys. A key added to the factory without a line
// here escapes the test, so the count below pins the factory's size.
const agentKeys: Record<string, readonly unknown[]> = {
  inspectService: agentReadKeys.inspectService('svc-1'),
  inspectContainer: agentReadKeys.inspectContainer('ctr-1'),
  inspectNode: agentReadKeys.inspectNode('node-1'),
  inspectNetwork: agentReadKeys.inspectNetwork('net-1'),
  inspectConfig: agentReadKeys.inspectConfig('cfg-1'),
  inspectSecret: agentReadKeys.inspectSecret('sec-1'),
  inspectVolume: agentReadKeys.inspectVolume('agent-1', 'data'),
  statsService: agentReadKeys.statsService('svc-1'),
  statsContainer: agentReadKeys.statsContainer('ctr-1'),
  healthContainer: agentReadKeys.healthContainer('ctr-1'),
}

// The roots the event stream and the mutation paths invalidate. TanStack matches by prefix, so a
// key under any of these would be refetched — a node round trip — every time that root is.
const listRoots: Record<string, readonly unknown[]> = {
  services: serviceKeys.all,
  containers: containerKeys.all,
  workloads: workloadKeys.all,
  nodes: nodeKeys.all,
  networks: networkKeys.all,
  volumes: volumeKeys.all,
  configs: configKeys.all,
  secrets: secretKeys.all,
  images: imageKeys.all,
}

function isPrefix(prefix: readonly unknown[], key: readonly unknown[]): boolean {
  return prefix.length <= key.length && prefix.every((part, idx) => part === key[idx])
}

describe('agentReadKeys', () => {
  it('covers every factory entry', () => {
    expect(Object.keys(agentKeys).sort()).toEqual(
      Object.keys(agentReadKeys).filter((name) => name !== 'all').sort(),
    )
  })

  it.each(Object.entries(agentKeys))('%s sits under the agent-read root', (_name, key) => {
    expect(isPrefix(agentReadKeys.all, key)).toBe(true)
  })

  it.each(Object.entries(agentKeys))('%s is under no list root', (_name, key) => {
    for (const [root, prefix] of Object.entries(listRoots)) {
      expect(isPrefix(prefix, key), `${root} is a prefix`).toBe(false)
    }
  })

  // A volume name identifies a volume only with its node.
  it('keys the same volume name on two nodes apart', () => {
    expect(agentReadKeys.inspectVolume('agent-1', 'data'))
      .not.toEqual(agentReadKeys.inspectVolume('agent-2', 'data'))
  })
})
