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

import {
  formatCpuPercent,
  formatHostMemory,
  formatMemory,
  formatMemoryBinary,
  formatUsedOfTotal,
  NO_VALUE,
} from './statsFormat'

describe('formatCpuPercent', () => {
  it('distinguishes a genuinely idle container from one that could not be sampled', () => {
    expect(formatCpuPercent(0)).toBe('0.0%')
    expect(formatCpuPercent(null)).toBe(NO_VALUE)
    expect(formatCpuPercent(undefined)).toBe(NO_VALUE)
  })

  it('keeps one decimal and allows values above 100 on a multi-core host', () => {
    expect(formatCpuPercent(14.26)).toBe('14.3%')
    expect(formatCpuPercent(230)).toBe('230.0%')
  })
})

describe('formatMemory', () => {
  it('renders used / limit when the limit is a real ceiling', () => {
    expect(formatMemory(500_000_000, 2_000_000_000)).toBe('500.0 MB / 2.0 GB')
  })

  it('drops a limit that is not above usage — Docker reports host memory for unlimited containers', () => {
    expect(formatMemory(500_000_000, 500_000_000)).toBe('500.0 MB')
    expect(formatMemory(500_000_000, null)).toBe('500.0 MB')
    expect(formatMemory(500_000_000)).toBe('500.0 MB')
  })

  it('renders an em dash only when usage itself is missing', () => {
    expect(formatMemory(0)).toBe('0 B')
    expect(formatMemory(null)).toBe(NO_VALUE)
  })
})

describe('formatMemoryBinary', () => {
  it('writes memory in binary units, whole below a gibibyte', () => {
    expect(formatMemoryBinary(98 * 1024 * 1024)).toBe('98 MiB')
    expect(formatMemoryBinary(1.5 * 1024 ** 3)).toBe('1.5 GiB')
    expect(formatMemoryBinary(512)).toBe('512 B')
  })

  it('keeps an unread value a dash, not zero', () => {
    expect(formatMemoryBinary(null)).toBe(NO_VALUE)
  })
})

describe('formatHostMemory', () => {
  it('writes a whole number of GiB without a decimal, and keeps one otherwise', () => {
    expect(formatHostMemory(32 * 1024 ** 3)).toBe('32 GiB')
    expect(formatHostMemory(31.2 * 1024 ** 3)).toBe('31.2 GiB')
    expect(formatHostMemory(null)).toBe('—')
  })
})

describe('formatUsedOfTotal', () => {
  it('writes both figures in the total\'s unit, the unit once', () => {
    expect(formatUsedOfTotal(64e9, 120e9)).toEqual({ used: '64', total: '120 GB' })
    expect(formatUsedOfTotal(900e9, 1.5e12)).toEqual({ used: '0.9', total: '1.5 TB' })
  })
})
