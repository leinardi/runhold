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
import ChipList from './ChipList.vue'
import { mountWithI18n } from '@/test/mount'

describe('ChipList', () => {
  it('writes a label as its key and value with no separator between them', () => {
    const wrapper = mountWithI18n(ChipList, { props: { items: { 'traefik.enable': 'true' }, kind: 'label' } })

    const chip = wrapper.find('.speckip')
    expect(chip.find('.ck').text()).toBe('traefik.enable')
    expect(chip.find('.cv').text()).toBe('true')
    expect(chip.text()).not.toContain(':')
  })

  it('leaves the value out when it is redacted', () => {
    const wrapper = mountWithI18n(ChipList, { props: { items: { TOKEN: 'secret' }, redacted: true } })

    expect(wrapper.find('.cv').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('secret')
  })
})
