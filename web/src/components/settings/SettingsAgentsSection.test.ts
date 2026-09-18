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

function mountSection(agents: Agent[], targetVersion: string | null = '0.9.0') {
  return mountWithI18n(SettingsAgentsSection, { props: { agentsData: agents, targetVersion } })
}

describe('SettingsAgentsSection', () => {
  it('labels the fleet columns', () => {
    const wrapper = mountSection([agent()])

    expect(wrapper.findAll('thead th').map((th) => th.text())).toEqual([
      'Hostname', 'Node', 'Status', 'Build', 'Enrolled', 'Last seen', 'Last error',
    ])
  })

  it('names an agent bound to no node instead of leaving the cell blank', () => {
    const wrapper = mountSection([
      agent({ agentId: 'a-bound', nodeId: 'node-abcdef1234567890' }),
      agent({ agentId: 'a-free', hostname: 'tethys', nodeId: null }),
    ])

    const rows = wrapper.findAll('tbody tr')
    expect(rows[0].find('.not-bound').exists()).toBe(false)
    expect(rows[0].text()).toContain('node-abcdef1')
    expect(rows[1].get('.not-bound').text()).toBe('not bound')
    expect(wrapper.get('.agents-callout').text()).toContain('1 enrolled agent bound to no node.')
  })

  it('marks a build only when it differs from the controller\'s, and never claims which is newer', () => {
    const wrapper = mountSection([
      agent({ agentId: 'a-same', version: '0.9.0' }),
      agent({ agentId: 'a-other', hostname: 'rhea', version: '0.8.1' }),
    ])

    const rows = wrapper.findAll('tbody tr')
    expect(rows[0].find('.agent-skew').exists()).toBe(false)

    const marker = rows[1].get('.agent-skew')
    expect(marker.text()).toBe('differs')
    expect(marker.attributes('title')).toBe('The controller build is 0.9.0')
    expect(wrapper.text()).toContain('1 agent on a different build than the controller.')
    expect(wrapper.text()).not.toMatch(/older|newer|outdated/i)
  })

  it('does not mark a build when either side is unknown', () => {
    const unknownAgent = mountSection([agent({ version: null })])
    expect(unknownAgent.find('.agent-skew').exists()).toBe(false)
    expect(unknownAgent.get('td.build').text()).toBe('—')

    const unknownTarget = mountSection([agent({ version: '0.8.1' })], null)
    expect(unknownTarget.find('.agent-skew').exists()).toBe(false)
    expect(unknownTarget.text()).not.toContain('different build')
  })

  it('opens the last error into its own row, with an icon-only copy control', async () => {
    const wrapper = mountSection([agent({ status: 'degraded', lastError: dockerError })])

    expect(wrapper.get('.agent-pill').text()).toBe('Degraded')
    expect(wrapper.find('.agent-err-row').exists()).toBe(false)

    const trigger = wrapper.get('button.agent-err')
    expect(trigger.attributes('aria-expanded')).toBe('false')
    await trigger.trigger('click')
    expect(trigger.attributes('aria-expanded')).toBe('true')

    const row = wrapper.get('.agent-err-row')
    expect(row.get('pre').text()).toBe(dockerError)

    // The copy control names what it copies instead of printing the message a second time.
    const copy = row.get('button.idline')
    expect(copy.text()).toBe('')
    expect(copy.attributes('aria-label')).toBe('Copy error message')
    expect(row.text().split(dockerError)).toHaveLength(2)

    await trigger.trigger('click')
    expect(wrapper.find('.agent-err-row').exists()).toBe(false)
  })

  it('renders a dash and no disclosure when there is no last error', () => {
    const wrapper = mountSection([agent({ lastError: null })])

    expect(wrapper.find('button.agent-err').exists()).toBe(false)
    expect(wrapper.get('td.agent-err-cell').text()).toBe('—')
    expect(wrapper.get('.agent-pill').text()).toBe('Online')
  })
})
