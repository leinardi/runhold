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
import { hostnamesOf } from './useNodeNames'
import { makeNode } from '@/test/fixtures'

describe('hostnamesOf', () => {
  it('names each id by its host, in order, falling back to the id itself', () => {
    const nodes = [makeNode({ nodeId: 'n1', hostname: 'castor' }), makeNode({ nodeId: 'n2', hostname: 'pollux' })]

    expect(hostnamesOf(nodes, ['n2', 'unknown', 'n1'])).toEqual(['pollux', 'unknown', 'castor'])
    expect(hostnamesOf([], ['n1'])).toEqual(['n1'])
  })
})
