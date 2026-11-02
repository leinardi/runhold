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
import RuntimeResourcesSection from './RuntimeResourcesSection.vue'
import { mountWithI18n } from '@/test/mount'

function mountSection(overrides: Record<string, unknown> = {}) {
  return mountWithI18n(RuntimeResourcesSection, {
    props: { cpuText: '1.0%', memText: '12 MB', statsStale: false, ports: [], networks: [], mounts: [], ...overrides },
  })
}

function statKeys(wrapper: ReturnType<typeof mountSection>): string[] {
  return wrapper.findAll('.rt-stat .rk').map((key) => key.text())
}

describe('RuntimeResourcesSection', () => {
  // QA-100: with none, the table below already says "No published ports." and "No mounts.", so a
  // "—" count above it would say it twice.
  it('drops the Ports and Mounts counts when the tables below have none', () => {
    const wrapper = mountSection()

    expect(statKeys(wrapper)).not.toContain('Ports')
    expect(statKeys(wrapper)).not.toContain('Mounts')
    expect(wrapper.text()).toContain('No published ports.')
    expect(wrapper.text()).toContain('No mounts.')
  })

  it('counts ports and mounts when there are some', () => {
    const wrapper = mountSection({
      ports: [{ published: 8080, target: 80, proto: 'tcp' }],
      mounts: [{ type: 'volume', src: 'data', dest: '/data' }, { type: 'bind', src: '/etc/x', dest: '/x', ro: true }],
    })

    const values = wrapper.findAll('.rt-stat').map((stat) => stat.text())
    expect(values).toContain('Ports1')
    expect(values).toContain('Mounts2')
  })
})
