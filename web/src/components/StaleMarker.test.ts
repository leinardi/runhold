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
import StaleMarker from './StaleMarker.vue'
import { mountWithI18n } from '@/test/mount'

describe('StaleMarker', () => {
  // The mark is named by its visible word; the last contact is the tooltip. An aria-label on the
  // span would replace "stale" for a screen reader, on an element ARIA does not let be named.
  it('reads "stale", with the last contact as its title only', () => {
    const wrapper = mountWithI18n(StaleMarker, {
      props: { stale: true, lastSeenAt: new Date(Date.now() - 6 * 60_000).toISOString() },
    })

    expect(wrapper.text()).toBe('stale')
    expect(wrapper.attributes('title')).toContain('6m')
    expect(wrapper.attributes('aria-label')).toBeUndefined()
  })
})
