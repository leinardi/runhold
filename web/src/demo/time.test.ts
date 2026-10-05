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
import { DEMO_NOW, relativeToISO } from './time'

const BASE_TIME = '2026-08-17T10:00:00.000Z'

describe('relativeToISO', () => {
  it('anchors relative fixture values to the supplied time', () => {
    expect(relativeToISO('6m ago', BASE_TIME)).toBe('2026-08-17T09:54:00.000Z')
    expect(relativeToISO('3h', BASE_TIME)).toBe('2026-08-17T07:00:00.000Z')
  })

  it('preserves fixture offsets for time-only values', () => {
    expect(relativeToISO('13:46:02', BASE_TIME)).toBe('2026-08-17T09:41:02.000Z')
  })

  it('preserves fixture offsets for absolute values', () => {
    expect(relativeToISO('2026-05-31 02:00', BASE_TIME)).toBe('2026-08-13T21:55:00.000Z')
    expect(relativeToISO('2026-06-04 02:00', BASE_TIME)).toBe('2026-08-17T21:55:00.000Z')
    expect(relativeToISO('2026-05-08 12:00:00', BASE_TIME)).toBe('2026-07-22T07:55:00.000Z')
    expect(relativeToISO('2026-05-08 12:00:00 UTC', BASE_TIME)).toBe('2026-07-22T07:55:00.000Z')
  })

  it('uses the supplied time for now and unknown values', () => {
    expect(relativeToISO('now', BASE_TIME)).toBe(BASE_TIME)
    expect(relativeToISO('—', BASE_TIME)).toBe(BASE_TIME)
  })

  it('uses the demo load time by default', () => {
    expect(relativeToISO('6m ago')).toBe(new Date(new Date(DEMO_NOW).getTime() - 6 * 60_000).toISOString())
  })
})
