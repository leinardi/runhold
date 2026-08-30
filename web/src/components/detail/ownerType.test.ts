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
import { ownerType } from './ownerType'
import type { Container } from '@/api/containers'

function container(overrides: Partial<Container>): Container {
  return {
    containerId: 'ctr-1',
    name: 'app',
    imageRef: 'nginx:1',
    status: 'running',
    restartCount: 0,
    agentId: 'agent-1',
    collectedAt: '2026-01-01T00:00:00Z',
    ...overrides,
  } as Container
}

describe('ownerType', () => {
  it('is Swarm when the container belongs to a service', () => {
    expect(ownerType(container({ serviceId: 'svc-1', composeProject: 'media' }))).toBe('Swarm')
  })

  it('is Compose only when both project and service labels are present', () => {
    expect(ownerType(container({ composeProject: 'media', composeService: 'web' }))).toBe('Compose')
  })

  // The project label alone says a container was once associated with a project, not that Compose
  // owns it now — anything can set it, `docker run --label` included. Calling such a container
  // Compose-owned promises that a service will reconcile it, and none exists.
  it('is Standalone when only the project label is present', () => {
    expect(ownerType(container({ composeProject: 'media' }))).toBe('Standalone')
  })

  it('is Standalone with no ownership labels at all', () => {
    expect(ownerType(container({}))).toBe('Standalone')
  })
})
