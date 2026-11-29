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
import { mountWithI18n } from '@/test/mount'
import PrunePlanCategories from './PrunePlanCategories.vue'

describe('PrunePlanCategories', () => {
  // QA-135: images count only the bytes no other image shares, and the build cache only what is
  // neither shared nor in use, so both read as floors; the other categories are exact.
  it('marks the images and build-cache bytes as floors', () => {
    const wrapper = mountWithI18n(PrunePlanCategories, {
      props: {
        result: {
          containers: { count: 2, spaceReclaimed: 1_000_000_000, protectedSkipped: 0 },
          images: { count: 3, spaceReclaimed: 2_000_000_000, protectedSkipped: 0 },
          buildCache: { count: 4, spaceReclaimed: 3_000_000_000, protectedSkipped: 0 },
        },
      },
    })

    expect(wrapper.findAll('.pt-size').map(size => size.text())).toEqual(['1.0 GB', '≥ 2.0 GB', '≥ 3.0 GB'])
  })
})
