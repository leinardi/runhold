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
import { containerStatus } from './containerStatus'

describe('containerStatus', () => {
  it('reads an exited container with code 0 as complete', () => {
    expect(containerStatus({ status: 'exited', exitCode: 0 })).toBe('complete')
  })

  it('reads an exited container with a non-zero code as failed', () => {
    expect(containerStatus({ status: 'exited', exitCode: 137 })).toBe('failed')
  })

  it('reads an exited container whose code is unknown as failed, never complete', () => {
    expect(containerStatus({ status: 'exited', exitCode: null })).toBe('failed')
    expect(containerStatus({ status: 'exited' })).toBe('failed')
  })

  it('reads a created container whose start failed as failed', () => {
    expect(containerStatus({ status: 'created', error: 'exec: "nope": executable file not found' })).toBe('failed')
    expect(containerStatus({ status: 'created', exitCode: 127 })).toBe('failed')
  })

  it('reads a created container with no error and code 0 or unknown as pending', () => {
    expect(containerStatus({ status: 'created', exitCode: 0, error: null })).toBe('pending')
    expect(containerStatus({ status: 'created', error: '' })).toBe('pending')
    expect(containerStatus({ status: 'created' })).toBe('pending')
  })

  it('keeps the other engine states', () => {
    expect(containerStatus({ status: 'running' })).toBe('running')
    expect(containerStatus({ status: 'dead' })).toBe('failed')
    expect(containerStatus({ status: 'paused' })).toBe('paused')
    expect(containerStatus({ status: 'restarting' })).toBe('restarting')
  })
})
