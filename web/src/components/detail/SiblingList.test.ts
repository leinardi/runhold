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
import SiblingList from './SiblingList.vue'
import StatusBadge from '@/components/StatusBadge.vue'
import { mountWithI18n } from '@/test/mount'

const siblings = [
  { id: 'c1', label: 'media-jellyfin-1', state: 'running' as const, node: 'pollux', isCurrent: true, hasContainer: true },
  { id: 'c2', label: 'media-jellyfin-2', state: 'failed' as const, node: 'castor', isCurrent: false, hasContainer: true },
  { id: 't3', label: 'media.3', state: 'pending' as const, node: null, isCurrent: false, hasContainer: false },
]

describe('SiblingList', () => {
  it('names each instance with its state and node, and marks this one', () => {
    const wrapper = mountWithI18n(SiblingList, { props: { siblings } })

    const rows = wrapper.findAll('.sib')
    expect(wrapper.findAllComponents(StatusBadge).map((b) => b.props('status'))).toEqual(['running', 'failed', 'pending'])
    expect(rows[0].find('.nodechip').text()).toBe('pollux')
    expect(rows[0].find('.sib-tag').text()).toBe('this instance')
    expect(rows[0].attributes('aria-current')).toBe('true')
    expect(rows[0].attributes('disabled')).toBeDefined()
    expect(rows[1].find('.sib-tag').exists()).toBe(false)
    expect(rows[1].attributes('aria-current')).toBeUndefined()
    expect(rows[2].find('.nodechip').exists()).toBe(false)
    expect(rows[2].find('.sib-go').text()).toBe('task')
  })

  it('opens a container sibling as a container and a container-less task as a task', async () => {
    const wrapper = mountWithI18n(SiblingList, { props: { siblings } })

    const rows = wrapper.findAll('.sib')
    await rows[1].trigger('click')
    await rows[2].trigger('click')

    expect(wrapper.emitted('open-container')).toEqual([['c2']])
    expect(wrapper.emitted('open-task')).toEqual([['t3']])
  })
})
