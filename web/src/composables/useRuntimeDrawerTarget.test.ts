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
import { useRuntimeDrawerTarget } from './useRuntimeDrawerTarget'

describe('useRuntimeDrawerTarget', () => {
  it('starts closed on the inspect tab', () => {
    const { showRuntime, runtimeTab } = useRuntimeDrawerTarget()

    expect(showRuntime.value).toBe(false)
    expect(runtimeTab.value).toBe('inspect')
  })

  it('opens on the requested tab, and keeps that tab once closed', () => {
    const { showRuntime, runtimeTab, openRuntime } = useRuntimeDrawerTarget()

    openRuntime('logs')

    expect(showRuntime.value).toBe(true)
    expect(runtimeTab.value).toBe('logs')

    showRuntime.value = false

    expect(runtimeTab.value).toBe('logs')
  })
})
