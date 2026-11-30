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

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useReducedMotion } from './useReducedMotion'

// The operating system's preference, and the listener the store registers on it.
let systemMatches = false
const listeners: ((event: { matches: boolean }) => void)[] = []

describe('useReducedMotion', () => {
  beforeEach(() => {
    localStorage.removeItem('runhold.reduceMotion')
    systemMatches = false
    vi.stubGlobal('matchMedia', () => ({
      get matches() { return systemMatches },
      addEventListener: (_: string, listener: (event: { matches: boolean }) => void) => listeners.push(listener),
    }))
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    localStorage.removeItem('runhold.reduceMotion')
  })

  it('follows the system preference while nothing is chosen', () => {
    systemMatches = true
    const { reducedMotion, initReducedMotion } = useReducedMotion()
    initReducedMotion()

    expect(reducedMotion.value).toBe(true)
    expect(document.documentElement.getAttribute('data-reduce-motion')).toBe('true')
    listeners.forEach((listener) => listener({ matches: false }))
    expect(reducedMotion.value).toBe(false)
    expect(document.documentElement.hasAttribute('data-reduce-motion')).toBe(false)
  })

  // QA-137: a choice outlives the page that made it, and a reload.
  it('keeps a choice over the system preference and across start-ups', () => {
    const { reducedMotion, initReducedMotion, toggleReducedMotion } = useReducedMotion()
    initReducedMotion()
    toggleReducedMotion()
    expect(reducedMotion.value).toBe(true)

    initReducedMotion()
    expect(reducedMotion.value).toBe(true)
    listeners.forEach((listener) => listener({ matches: false }))
    expect(reducedMotion.value).toBe(true)
    expect(document.documentElement.getAttribute('data-reduce-motion')).toBe('true')
  })
})
