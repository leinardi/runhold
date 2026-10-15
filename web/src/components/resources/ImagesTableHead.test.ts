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
import ImagesTableHead from './ImagesTableHead.vue'
import { mountWithI18n } from '@/test/mount'

describe('ImagesTableHead', () => {
  // Numeric columns are right-aligned, header included, over their right-aligned figures.
  it('aligns the Size and Used by headers as numeric columns', () => {
    const wrapper = mountWithI18n(ImagesTableHead, {
      props: { sortKey: null, sortDir: null },
    })

    const numeric = wrapper.findAll('th.num').map((th) => th.text())
    expect(numeric).toEqual(['Size', 'Used by'])
  })
})
