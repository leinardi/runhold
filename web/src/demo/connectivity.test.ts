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

import { afterEach, describe, expect, it } from 'vitest'

import { connectionState, isUnreachable, streamDegraded } from '@/composables/useConnectionState'
import { controllerStatus } from '@/composables/useControllerProbe'
import { demoControllerLost, setDemoControllerLost } from './connectivity'
import { demoFetch } from './index'

describe('demo connectivity simulation', () => {
  afterEach(() => {
    setDemoControllerLost(false)
  })

  // The switch drives the production connection model, so the banner, the pill and the action gate
  // all react through the code an operator would hit.
  it('marks the controller unreachable and drops the last status', () => {
    setDemoControllerLost(true)

    expect(demoControllerLost.value).toBe(true)
    expect(connectionState.value).toBe('unreachable')
    expect(isUnreachable.value).toBe(true)
    expect(controllerStatus.value).toBeNull()
  })

  it('recovers to connected with a fresh status when switched back', () => {
    setDemoControllerLost(true)
    setDemoControllerLost(false)

    expect(connectionState.value).toBe('connected')
    expect(streamDegraded.value).toBe(false)
    expect(controllerStatus.value?.version).toBe('v0.7.0-demo')
  })

  // Every request fails while lost, so the probe keeps confirming the loss on its own timer instead
  // of quietly answering and flipping the pill back to green.
  it('fails every demo request while the controller is lost', async () => {
    setDemoControllerLost(true)

    await expect(demoFetch('/api/controller/status')).rejects.toBeInstanceOf(TypeError)

    setDemoControllerLost(false)

    await expect(demoFetch('/api/controller/status')).resolves.toMatchObject({ version: 'v0.7.0-demo' })
  })
})
