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

import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import KV from './KV.vue'

describe('KV', () => {
  it('wraps a row marked wrap and leaves a plain row on one line', () => {
    const wrapper = mount(KV, {
      props: {
        rows: [
          { k: 'Policy', v: 'containers=true — stopped containers are removed', wrap: true },
          { k: 'Image', v: 'redis:7.2', mono: true },
        ],
      },
    })

    const values = wrapper.findAll('.v')
    expect(values[0]!.classes()).toContain('wrap')
    expect(values[1]!.classes()).not.toContain('wrap')
  })
})

// jsdom applies no stylesheet, so the rule is pinned by its source.
describe('KV styles', () => {
  const source = readFileSync(resolve(process.cwd(), 'src/components/detail/KV.vue'), 'utf8')

  it('lets a wrapped value break anywhere instead of ellipsising', () => {
    expect(source).toMatch(/\.v\.wrap \{ white-space: normal; overflow-wrap: anywhere; \}/)
  })
})
