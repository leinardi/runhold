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
import { flushPromises } from '@vue/test-utils'
import SettingsAgentsSection from './SettingsAgentsSection.vue'
import { mountWithI18n } from '@/test/mount'
import type { Agent } from '@/api/agents'

const mocks = await vi.hoisted(async () => {
  const { toastSpies } = await import('@/test/mocks')
  return {
    ...toastSpies(),
    invalidateQueries: vi.fn(),
    revokeAgent: vi.fn().mockResolvedValue(undefined),
    isAdmin: { value: true },
    nodeNames: new Map<string, string>(),
  }
})

// A computed over the mock flag, not the flag itself: the component reads isAdmin in its template,
// where only a real ref unwraps — a plain object would be truthy whatever the test set.
vi.mock('@/composables/useSession', async () => {
  const { computed } = await import('vue')
  return { useSession: () => ({ isAdmin: computed(() => mocks.isAdmin.value) }) }
})

vi.mock('@/composables/useNodeNames', async () => {
  const { computed } = await import('vue')
  return { useNodeNames: () => ({ nameOf: computed(() => (id: string) => mocks.nodeNames.get(id) ?? null) }) }
})

vi.mock('@tanstack/vue-query', () => ({
  useQueryClient: () => ({ invalidateQueries: mocks.invalidateQueries }),
}))

vi.mock('@/composables/useToast', () => ({
  useToast: () => ({ error: mocks.error, success: mocks.success }),
}))

vi.mock('@/api/mutations', () => ({
  revokeAgent: mocks.revokeAgent,
}))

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
    revokedAt: null,
    ...overrides,
  }
}

function mountSection(agents: Agent[], targetVersion: string | null = '0.9.0') {
  return mountWithI18n(SettingsAgentsSection, { props: { agentsData: agents, targetVersion } })
}

const REVOKE = 'button[aria-label^="Revoke credential for"]'

// The confirmation renders through a portal, so what it shows is read off the document.
function dialogEl(): HTMLElement {
  return document.querySelector<HTMLElement>('[role="alertdialog"]')!
}

// TableScrollWrap observes its own width for the pinned-column shadow.
beforeEach(() => {
  mocks.nodeNames.clear()
  vi.stubGlobal('ResizeObserver', class {
    observe() {}
    disconnect() {}
  })
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('SettingsAgentsSection', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mocks.isAdmin.value = true
    mocks.revokeAgent.mockResolvedValue(undefined)
  })

  // The section is the fleet, not a second health page: it says where health is read instead.
  it('points to Nodes for agent health', () => {
    const help = mountSection([agent()]).get('.agents-help')

    expect(help.text()).toBe(
      'Agent health is read on Nodes — this page is the fleet: who is enrolled, on what build, and bound to which node.',
    )
    expect(help.findAll('b').map((b) => b.text())).toEqual(['health', 'Nodes'])
  })

  it('separates the callout sentences', () => {
    const callout = mountSection([
      agent({ nodeId: null, version: '0.8.1' }),
      agent({ agentId: 'agent-2', revokedAt: '2026-09-10T10:00:00Z' }),
    ]).get('.agents-callout span')

    expect(callout.text()).toMatch(/hidden\. 1 agent on a different build/)
    expect(callout.text()).toMatch(/outside it\. 1 agent whose credential/)
  })

  it('labels the fleet columns', () => {
    mocks.isAdmin.value = false
    const wrapper = mountSection([agent()])

    expect(wrapper.findAll('thead th').map((th) => th.text())).toEqual([
      'Hostname', 'Node', 'Status', 'Build', 'Enrolled', 'Last seen', 'Last error',
    ])
  })

  it('names each row by its hostname', () => {
    const header = mountSection([agent({ hostname: 'castor' })]).get('tbody tr:first-child > th')

    expect(header.attributes('scope')).toBe('row')
    expect(header.text()).toBe('castor')
  })

  // Enrolled is a join date, stated the same in every timezone; Last seen is a heartbeat age.
  it('dates the enrolment and ages the last heartbeat', () => {
    mocks.isAdmin.value = false
    // Counted from the end: Last error closes a viewer's row.
    const cells = mountSection([agent()]).findAll('tbody tr:first-child > td')

    expect(cells.at(-3)?.text()).toBe('2026-09-01')
    expect(cells.at(-2)?.get('time').attributes('datetime')).toBe('2026-09-16T10:00:00.000Z')
    expect(cells.at(-2)?.text()).toMatch(/ago$/)
  })

  it('ages a heartbeat under a minute in seconds', () => {
    mocks.isAdmin.value = false
    const cells = mountSection([agent({ lastSeenAt: new Date(Date.now() - 40_000).toISOString() })]).findAll('tbody tr:first-child > td')

    expect(cells.at(-2)?.text()).toBe('40s ago')
  })

  it('gives an admin an actions column that a viewer never sees', () => {
    const admin = mountSection([agent()])
    expect(admin.findAll('thead th').at(-1)?.text()).toBe('Actions')
    expect(admin.find(REVOKE).exists()).toBe(true)

    mocks.isAdmin.value = false
    const viewer = mountSection([agent()])
    expect(viewer.findAll('thead th').map((th) => th.text())).not.toContain('Actions')
    expect(viewer.find(REVOKE).exists()).toBe(false)
  })

  it('names the bound node, and falls back to its short ID while the node is unknown', () => {
    mocks.nodeNames.set('8b2870c3d2a14f0e9c7b', 'castor')
    const cells = mountSection([
      agent({ nodeId: '8b2870c3d2a14f0e9c7b' }),
      agent({ agentId: 'agent-2', nodeId: '5bc41e47bbbb4832' }),
    ]).findAll('tbody tr > td:first-of-type span.mono')

    expect(cells.map((cell) => cell.text())).toEqual(['castor', '5bc41e47bbbb'])
    expect(cells[0].attributes('title')).toBe('8b2870c3d2a14f0e9c7b')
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
    // The controller may have written it (a hello refusal's close reason), so no reporter is named.
    expect(row.get('.k').text()).toBe('Last error')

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

describe('SettingsAgentsSection revocation', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mocks.isAdmin.value = true
    mocks.revokeAgent.mockResolvedValue(undefined)
  })

  // Revoked is a separate fact from the connection status, so the row shows both: the agent is
  // offline because its session ended, and the credential is gone because an admin said so.
  it('shows the revoked state beside the status the agent still reports', () => {
    const wrapper = mountSection([
      agent({ agentId: 'a-live', hostname: 'castor' }),
      agent({
        agentId: 'a-revoked',
        hostname: 'pollux',
        status: 'offline',
        revokedAt: '2026-09-18T09:00:00Z',
      }),
    ])

    const rows = wrapper.findAll('tbody tr')
    expect(rows[0].find('.agent-revoked').exists()).toBe(false)

    const revoked = rows[1]
    expect(revoked.get('.agent-pill').text()).toBe('Offline')
    expect(revoked.get('.agent-revoked').text()).toBe('revoked')
    // The danger pill's dot, as every status pill carries one, not an icon of its own.
    expect(revoked.find('.agent-revoked .d').exists()).toBe(true)
    expect(revoked.find('.agent-revoked svg').exists()).toBe(false)
    // Side by side in one inline box of the Status cell, which stays a table cell rather than a flex
    // row; on a phone's card the box keeps both pills together beside the label.
    const box = revoked.get('.agent-revoked').element.parentElement
    expect(box).toBe(revoked.get('.agent-pill').element.parentElement)
    expect(box?.tagName).toBe('SPAN')
    expect(box?.parentElement?.classList.contains('status-cell')).toBe(true)
    expect(wrapper.get('.agents-callout').text()).toContain('1 agent whose credential was revoked.')
  })

  // Nothing is left to withdraw, so the action is replaced by when it happened rather than by a
  // button that would only ever answer 409.
  it('offers no revoke action for an agent that is already revoked', () => {
    const wrapper = mountSection([agent({ revokedAt: '2026-09-18T09:00:00Z' })])

    expect(wrapper.find(REVOKE).exists()).toBe(false)
    expect(wrapper.find('.revoked-at').exists()).toBe(true)
  })

  it('labels the revoke action with a word, not an icon alone', () => {
    const button = mountSection([agent({ hostname: 'castor' })]).get(REVOKE)

    expect(button.text()).toBe('Revoke')
    expect(button.attributes('aria-label')).toBe('Revoke credential for castor')
  })

  // One action per row needs no toolbar around it: a toolbar named "Actions" on every row is one
  // more stop that tells a screen reader nothing the row-named button does not.
  it('puts the revoke button straight in the actions cell', () => {
    const wrapper = mountSection([agent({ hostname: 'castor' })])

    expect(wrapper.find('[role="toolbar"]').exists()).toBe(false)
    expect(wrapper.get(REVOKE).element.parentElement?.classList.contains('col-actions')).toBe(true)
  })

  it('says when an already revoked agent was revoked', () => {
    const wrapper = mountSection([agent({ revokedAt: new Date().toISOString() })])

    expect(wrapper.get('.revoked-at').text()).toMatch(/^Revoked /)
  })

  it('names the blast radius before revoking, and says IaC is untouched', async () => {
    const wrapper = mountSection([agent({ hostname: 'castor' })])

    await wrapper.get(REVOKE).trigger('click')
    await flushPromises()

    expect(wrapper.findComponent({ name: 'AgentRevokeDialog' }).props('open')).toBe(true)

    const el = dialogEl()
    expect(el.getAttribute('data-variant')).toBe('consequences')
    expect(el.classList.contains('wide')).toBe(true)
    // The hostname is the subject of the sentence, set in bold without any v-html.
    expect(el.querySelector('strong')?.textContent).toBe('castor')
    expect(el.textContent).toContain('will no longer be able to connect to this controller')

    const steps = [...el.querySelectorAll('.md-steps li')].map((li) => li.textContent ?? '')
    expect(steps).toHaveLength(5)
    expect(steps[0]).toMatch(/session ends immediately/)
    expect(el.querySelector('.md-steps li:nth-child(3) b')?.textContent).toBe('Nothing on the host is changed.')
    expect(steps[2]).toMatch(/keep running exactly as declared/)
    expect(steps[4]).toMatch(/audit log/)

    const note = el.querySelector('.md-note')!
    expect(note.querySelector('b')?.textContent).toBe('Node-scoped:')
    expect(note.textContent).toContain('this revokes the credential held by castor only')
  })

  // Revoking removes nothing and changes no workload: the scope line is the Runhold-side one.
  it('states the Runhold-side scope, never a runtime one', async () => {
    const wrapper = mountSection([agent({ hostname: 'castor' })])

    await wrapper.get(REVOKE).trigger('click')
    await flushPromises()

    const scope = dialogEl().querySelector('.scope')?.textContent ?? ''
    expect(scope).toContain('Runhold-side change')
    expect(scope).not.toContain('Runtime action')
  })

  it('revokes on confirm, reports it and refetches the list', async () => {
    const wrapper = mountSection([agent({ agentId: 'a-1', hostname: 'castor' })])

    await wrapper.get(REVOKE).trigger('click')
    wrapper.findComponent({ name: 'AgentRevokeDialog' }).vm.$emit('confirm')
    await flushPromises()

    expect(mocks.revokeAgent).toHaveBeenCalledWith('a-1')
    expect(mocks.success).toHaveBeenCalled()
    expect(mocks.invalidateQueries).toHaveBeenCalledWith({ queryKey: ['agents'] })
    expect(wrapper.findComponent({ name: 'AgentRevokeDialog' }).props('open')).toBe(false)
  })

  it('reports a refused revocation and still refetches, because the list is what says why', async () => {
    mocks.revokeAgent.mockRejectedValue(new Error('conflict'))
    const wrapper = mountSection([agent({ agentId: 'a-1' })])

    await wrapper.get(REVOKE).trigger('click')
    wrapper.findComponent({ name: 'AgentRevokeDialog' }).vm.$emit('confirm')
    await flushPromises()

    expect(mocks.error).toHaveBeenCalled()
    expect(mocks.success).not.toHaveBeenCalled()
    expect(mocks.invalidateQueries).toHaveBeenCalledWith({ queryKey: ['agents'] })
  })

  it('closes the confirmation without revoking when it is cancelled', async () => {
    const wrapper = mountSection([agent()])

    await wrapper.get(REVOKE).trigger('click')
    wrapper.findComponent({ name: 'AgentRevokeDialog' }).vm.$emit('cancel')
    await flushPromises()

    expect(mocks.revokeAgent).not.toHaveBeenCalled()
    expect(wrapper.findComponent({ name: 'AgentRevokeDialog' }).props('open')).toBe(false)
  })
})
