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
import SafeToRemoveCell from './SafeToRemoveCell.vue'
import { mountWithI18n } from '@/test/mount'

describe('SafeToRemoveCell', () => {
  it.each([
    ['safe', 'Safe to remove', 'yes'],
    ['in-use', 'In use', 'no'],
    ['unknown', 'Unknown', 'unknown'],
  ] as const)('reads %s as the consumer answer when removal is supported', (safeToRemove, label, cls) => {
    const pill = mountWithI18n(SafeToRemoveCell, { props: { safeToRemove } }).get('.safe')

    expect(pill.text()).toBe(label)
    expect(pill.classes()).toContain(cls)
  })

  // QA-10: Docker's predefined networks are unused and still not removable; the server says so, and
  // "Safe to remove" beside them would offer a removal the preflight then refuses.
  it('says Not removable, with the server\'s reason, whatever the consumer answer', () => {
    const wrapper = mountWithI18n(SafeToRemoveCell, {
      props: { safeToRemove: 'safe', removalEligible: false, removalBlockedReason: 'network "host" is predefined by Docker' },
    })

    const pill = wrapper.get('.safe')
    expect(pill.text()).toBe('Not removable')
    expect(pill.classes()).toContain('no')
    // Only a pill with a reason is a tooltip trigger, and a focusable one, so the reason is reachable.
    expect(pill.attributes('tabindex')).toBe('0')
    expect(wrapper.findComponent({ name: 'Tooltip' }).exists()).toBe(true)
  })
})
