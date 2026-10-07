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
import { DEMO_NOW, FIXTURE_NOW, fixtureDateToISO, relativeToISO } from './time'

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

describe('fixtureDateToISO', () => {
  const originalTZ = process.env.TZ

  afterEach(() => {
    if (originalTZ === undefined) delete process.env.TZ
    else process.env.TZ = originalTZ
  })

  // The viewer's zone must never move the date: a UTC-12 and a UTC+14 viewer straddle every UTC
  // day, so a local-time read anywhere in the helper would land one of them on a neighbouring date.
  // The offsets are checked so a runtime that ignored TZ could not pass vacuously.
  const zones: [string, number][] = [
    ['UTC', 0],
    ['Etc/GMT+12', 720],
    ['Etc/GMT-12', -720],
    ['Pacific/Auckland', -720],
    ['Pacific/Kiritimati', -840],
  ]

  describe.each(zones)('under TZ=%s', (zone, offsetMinutes) => {
    it('runs in that zone', () => {
      process.env.TZ = zone
      expect(new Date(FIXTURE_NOW).getTimezoneOffset()).toBe(offsetMinutes)
    })

    it('keeps the fixture date on the anchor day, whatever its time of day', () => {
      process.env.TZ = zone
      expect(fixtureDateToISO('2026-04-02', FIXTURE_NOW)).toBe('2026-04-02T00:00:00.000Z')
      expect(fixtureDateToISO('2026-04-02', '2026-06-03T02:05:00.000Z')).toBe('2026-04-02T00:00:00.000Z')
      expect(fixtureDateToISO('2026-04-02', '2026-06-03T23:59:00.000Z')).toBe('2026-04-02T00:00:00.000Z')
    })

    it('moves the date by whole UTC days', () => {
      process.env.TZ = zone
      expect(fixtureDateToISO('2026-04-02', '2026-06-10T14:05:00.000Z')).toBe('2026-04-09T00:00:00.000Z')
    })

    it('gives null for anything but a bare, real calendar date', () => {
      process.env.TZ = zone
      for (const value of ['', '—', 'now', '9d ago', '2026-04-02 09:30', '2026-04-02T00:00:00Z', '2026-02-30', null, undefined]) {
        expect(fixtureDateToISO(value, FIXTURE_NOW)).toBeNull()
      }
    })
  })
})
