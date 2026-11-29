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
import { platformSpread } from './imagePlatforms'

const entry = (nodeId: string, platform: string, digest: string) => ({ nodeId, platform, digest })

describe('platformSpread', () => {
  it('counts distinct platforms first', () => {
    expect(platformSpread([entry('n1', 'linux/amd64', 'a'), entry('n2', 'linux/amd64', 'a'), entry('n3', 'linux/arm64', 'b')]))
      .toEqual({ unit: 'platforms', n: 2 })
  })

  // QA-182: one platform at two digests on one node read "+ 2 platforms".
  it('counts digests when every entry is one platform', () => {
    expect(platformSpread([entry('n1', 'linux/amd64', 'a'), entry('n1', 'linux/amd64', 'b')])).toEqual({ unit: 'digests', n: 2 })
  })

  it('counts nodes when platform and digest agree', () => {
    expect(platformSpread([entry('n1', 'linux/amd64', 'a'), entry('n2', 'linux/amd64', 'a')])).toEqual({ unit: 'nodes', n: 2 })
  })
})
