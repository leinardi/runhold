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

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import SettingsRegistriesSection from './SettingsRegistriesSection.vue'
import { mountWithI18n } from '@/test/mount'

function mountSection(registryHosts: string[]) {
  return mountWithI18n(SettingsRegistriesSection, {
    props: { serverInfo: { authMode: 'local_admin', registryHosts }, serverInfoError: false },
  })
}

describe('SettingsRegistriesSection', () => {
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

  // activity-settings.md § Registries: the configured private registry hosts, one mono Host column,
  // drawn as the console's standard table like the other Settings tables.
  it('lists each configured host in a standard table', () => {
    const wrapper = mountSection(['dhi.io', 'ghcr.io'])

    expect(wrapper.find('table').classes()).toContain('tbl')
    expect(wrapper.findAll('thead th').map(th => th.text())).toEqual(['Host'])
    const cells = wrapper.findAll('tbody td')
    expect(cells.map(td => td.text())).toEqual(['dhi.io', 'ghcr.io'])
    expect(cells[0]!.classes()).toContain('mono')
  })

  it('says so when no private registry is configured', () => {
    const wrapper = mountSection([])

    expect(wrapper.find('table').exists()).toBe(false)
    expect(wrapper.text()).toContain('No private registries configured.')
  })

  // Hosts are all the table shows, so the copy says where the rest is configured and what it
  // never shows, whether or not any host is listed.
  it('says where registries are configured and that their credentials are never shown', () => {
    for (const hosts of [['ghcr.io'], []]) {
      const wrapper = mountSection(hosts)

      expect(wrapper.get('.set-sechead .d').text()).toContain("configured in the controller's config file")
      expect(wrapper.get('.scope').text()).toBe(
        'Credentials are read from secret files or environment variables and never displayed. A failing registry only blocks update checks for its own images.',
      )
    }
  })
})
