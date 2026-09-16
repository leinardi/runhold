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

import { describe, it, expect } from 'vitest'
import SettingsAgentsSection from './SettingsAgentsSection.vue'
import { mountWithI18n } from '@/test/mount'
import type { Agent } from '@/api/agents'

const dockerError = 'docker info: Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?'

function agent(overrides: Partial<Agent> = {}): Agent {
  return {
    agentId: 'agent-1',
    displayName: 'castor',
    hostname: 'castor',
    os: 'linux',
    arch: 'amd64',
    engineVersion: '27.5.1',
    status: 'online',
    enrolledAt: '2026-09-01T10:00:00Z',
    lastSeenAt: '2026-09-16T10:00:00Z',
    lastError: null,
    ...overrides,
  }
}

function mountSection(agents: Agent[]) {
  return mountWithI18n(SettingsAgentsSection, { props: { agentsData: agents } })
}

describe('SettingsAgentsSection', () => {
  it('renders a degraded agent with its pill and its last error', () => {
    const wrapper = mountSection([agent({ status: 'degraded', lastError: dockerError })])

    const pill = wrapper.get('.agent-pill')
    expect(pill.classes()).toContain('agent-pill--degraded')
    expect(pill.text()).toBe('Degraded')

    // The cell is ellipsised, so the full error rides on the title.
    const cell = wrapper.get('td.last-error')
    expect(cell.text()).toBe(dockerError)
    expect(cell.attributes('title')).toBe(dockerError)
  })

  it('renders a dash and no title when there is no last error', () => {
    const wrapper = mountSection([agent({ lastError: null })])

    const cell = wrapper.get('td.last-error')
    expect(cell.text()).toBe('—')
    expect(cell.attributes('title')).toBeUndefined()
    expect(wrapper.get('.agent-pill').text()).toBe('Online')
  })

  it('labels the Last error column', () => {
    const wrapper = mountSection([agent()])

    expect(wrapper.findAll('thead th').map((th) => th.text())).toContain('Last error')
  })
})
