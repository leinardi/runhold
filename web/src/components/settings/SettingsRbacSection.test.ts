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

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import SettingsRbacSection from './SettingsRbacSection.vue'
import { mountWithI18n } from '@/test/mount'

describe('SettingsRbacSection', () => {
  beforeEach(() => {
    // TableScrollWrap observes its own width for the pinned-column shadow.
    vi.stubGlobal('ResizeObserver', class {
      observe() {}
      disconnect() {}
    })
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  // activity-settings.md § RBAC: the role each token holds, in the console's standard table.
  it('lists each token with its role as a pill in the shared table', () => {
    const wrapper = mountWithI18n(SettingsRbacSection, {
      props: {
        serverInfoError: false,
        serverInfo: {
          authMode: 'api_tokens',
          apiTokens: [{ name: 'admin-token', role: 'admin' }, { name: 'ci-viewer', role: 'viewer' }],
        } as never,
      },
    })

    expect(wrapper.find('table.tbl').exists()).toBe(true)
    const rows = wrapper.findAll('tbody tr')
    expect(rows.map((row) => row.find('td').text())).toEqual(['admin-token', 'ci-viewer'])
    expect(rows[0].find('.pill').classes()).toContain('info')
    expect(rows[0].find('.pill').text()).toBe('Admin')
    expect(rows[1].find('.pill').classes()).toContain('neutral')
    expect(rows[1].find('.pill').text()).toBe('Viewer')
  })
})
