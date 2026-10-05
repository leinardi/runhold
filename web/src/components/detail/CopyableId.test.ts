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
import CopyableId from './CopyableId.vue'

const FULL_ID = 'b1d7e9f4c0a891fe7d10ba22c91fe7d10ba22c9f2a1c7b4e8d3c1a77de9c2a1b8e44a8'

describe('CopyableId', () => {
  // Docker's short ID is the first 12 characters, as docker ps prints it. An ellipsis after it
  // claimed a cut-off that is not there.
  it('writes the short form as Docker does, without an ellipsis', () => {
    const wrapper = mountWithI18n(CopyableId, { props: { value: FULL_ID, short: true } })

    expect(wrapper.find('button').text()).toBe('b1d7e9f4c0a8')
  })

  it('writes the whole value when not short', () => {
    const wrapper = mountWithI18n(CopyableId, { props: { value: FULL_ID } })

    expect(wrapper.find('button').text()).toBe(FULL_ID)
  })
})
