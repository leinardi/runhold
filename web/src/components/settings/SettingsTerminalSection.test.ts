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
import { ref } from 'vue'
import { flushPromises } from '@vue/test-utils'
import SettingsTerminalSection from './SettingsTerminalSection.vue'
import { makeQueryClient, mountWithQuery } from '@/test/mountQuery'
import { routerLinkStub } from '@/test/stubs'
import { terminalSessionKeys, type TerminalSession } from '@/api/terminal'

const mocks = await vi.hoisted(async () => {
  const { toastSpies } = await import('@/test/mocks')
  return {
    toast: toastSpies(),
    listTerminalSessions: vi.fn(),
    endTerminalSession: vi.fn(() => Promise.resolve()),
  }
})

vi.mock('vue-router', async () => {
  const { routerLinkStub } = await import('@/test/stubs')
  return { RouterLink: routerLinkStub }
})

vi.mock('@/composables/useToast', () => ({ useToast: () => mocks.toast }))

vi.mock('@/composables/useSession', () => ({ useSession: () => ({ isAdmin: ref(true) }) }))

vi.mock('@/api/mutations', () => ({ endTerminalSession: mocks.endTerminalSession }))

vi.mock('@/api/terminal', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/terminal')>()),
  listTerminalSessions: mocks.listTerminalSessions,
}))

const session: TerminalSession = {
  sessionId: 'sess-1',
  containerId: 'deadbeef1234567890',
  containerName: 'qbittorrent',
  nodeId: 'node-castor',
  agentId: 'agent-castor',
  owner: { source: 'local_admin', actor: 'roberto' },
  shell: '/bin/sh',
  state: 'detached',
  startedAt: '2026-07-04T04:00:00Z',
  lastInputAt: '2026-07-04T04:12:00Z',
  attachedAt: '2026-07-04T04:00:01Z',
  detachedAt: '2026-07-04T04:20:00Z',
  attachCount: 1,
}

const END_SESSION = 'button[aria-label^="End session on"]'

async function mountSection(sessions: TerminalSession[], queryClient = makeQueryClient()) {
  mocks.listTerminalSessions.mockResolvedValue({ items: sessions, total: sessions.length })
  const wrapper = mountWithQuery(SettingsTerminalSection, { stubs: { RouterLink: routerLinkStub }, queryClient })
  await flushPromises()

  return wrapper
}

// The confirmation renders through a portal, so what it shows is read off the document.
function dialogEl(): HTMLElement {
  return document.querySelector<HTMLElement>('[role="alertdialog"]')!
}

describe('SettingsTerminalSection', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    // TableScrollWrap observes its own width for the pinned-column shadow.
    vi.stubGlobal('ResizeObserver', class {
      observe() {}
      disconnect() {}
    })
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  // An age under a minute counts its seconds, as Node Detail's heartbeat does.
  it('ages a last input under a minute in seconds', async () => {
    const wrapper = await mountSection([{ ...session, lastInputAt: new Date(Date.now() - 40_000).toISOString() }])

    expect(wrapper.get('td[data-label="Last input"]').text()).toBe('40s ago')
  })

  it('labels the end action with a word, and names the container it ends', async () => {
    const button = (await mountSection([session])).get(END_SESSION)

    expect(button.text()).toBe('End session')
    expect(button.attributes('aria-label')).toBe('End session on qbittorrent')
  })

  it('puts the end button straight in the actions cell, with no toolbar around it', async () => {
    const wrapper = await mountSection([session])

    expect(wrapper.find('[role="toolbar"]').exists()).toBe(false)
    expect(wrapper.get(END_SESSION).element.parentElement?.classList.contains('col-actions')).toBe(true)
  })

  it('names a container without a name by its short ID', async () => {
    const wrapper = await mountSection([{ ...session, containerName: '' }])

    expect(wrapper.get(END_SESSION).attributes('aria-label')).toBe('End session on deadbeef1234')
  })

  it('confirms as consequences on the Runhold side: the container in bold, the steps and the scope', async () => {
    const wrapper = await mountSection([session])

    await wrapper.get(END_SESSION).trigger('click')
    await flushPromises()

    const el = dialogEl()
    expect(el.getAttribute('data-variant')).toBe('consequences')
    expect(el.classList.contains('wide')).toBe(true)
    expect(el.querySelector('.mt')?.textContent?.trim()).toBe('End this terminal session?')
    expect(el.querySelector('strong')?.textContent).toBe('qbittorrent')
    expect(el.textContent).toContain('and asks its node agent to detach')

    const steps = [...el.querySelectorAll('.md-steps li')]
    expect(steps).toHaveLength(3)
    expect([...el.querySelectorAll('.md-steps li b')].map((b) => b.textContent)).toEqual([
      'The Runhold session ends, and the node agent is asked to detach from it.',
      'Declared configuration is untouched.',
    ])
    expect(steps[2]!.textContent).toMatch(/audit log/)
    expect(el.querySelector('.md-note')?.textContent).toContain('Session-scoped:')
    expect(el.querySelector('.scope')?.textContent).toContain('Runhold')
  })

  // The API lists only running sessions, so the refetch after End no longer carries this one. The
  // row stays, once, as ended, rather than vanishing as though End had done nothing.
  it('keeps an ended session listed once, as ended, after the refetch drops it', async () => {
    const other: TerminalSession = { ...session, sessionId: 'sess-2', containerName: 'sonarr' }
    const wrapper = await mountSection([session, other])

    mocks.listTerminalSessions.mockResolvedValue({ items: [other], total: 1 })
    await wrapper.get(END_SESSION).trigger('click')
    await flushPromises()
    dialogEl().querySelectorAll<HTMLButtonElement>('.mf button')[1]!.click()
    await flushPromises()

    expect(mocks.endTerminalSession).toHaveBeenCalledWith('sess-1')
    expect(mocks.listTerminalSessions.mock.calls.length).toBeGreaterThan(1)

    const rows = wrapper.findAll('tbody tr')
    expect(rows.map((row) => row.get('th').text())).toEqual(['sonarr', 'qbittorrent'])
    expect(rows[1]!.get('.pill').classes()).toContain('danger')
    expect(rows[1]!.get('.pill').text()).toBe('ended')
    expect(rows[1]!.text()).toContain('Session ended')
    expect(rows[1]!.find(END_SESSION).exists()).toBe(false)
    expect(rows[0]!.find(END_SESSION).exists()).toBe(true)
  })

  // A refetch that still reports the session as ending must not show it twice, and a section whose
  // only rows are ended ones keeps its table rather than falling back to "nothing is running".
  it('replaces a live row with its snapshot, and keeps the table while only ended rows remain', async () => {
    const queryClient = makeQueryClient()
    const wrapper = await mountSection([session], queryClient)

    mocks.listTerminalSessions.mockResolvedValue({ items: [{ ...session, state: 'ending' }], total: 1 })
    await wrapper.get(END_SESSION).trigger('click')
    await flushPromises()
    dialogEl().querySelectorAll<HTMLButtonElement>('.mf button')[1]!.click()
    await flushPromises()

    expect(wrapper.findAll('tbody tr')).toHaveLength(1)
    expect(wrapper.get('tbody .pill').text()).toBe('ended')

    // The event stream's next invalidation, once the session is gone from the server too.
    mocks.listTerminalSessions.mockResolvedValue({ items: [], total: 0 })
    const calls = mocks.listTerminalSessions.mock.calls.length
    await queryClient.invalidateQueries({ queryKey: terminalSessionKeys.all })
    await flushPromises()
    expect(mocks.listTerminalSessions.mock.calls.length).toBe(calls + 1)
    expect(wrapper.findAll('tbody tr')).toHaveLength(1)
    expect(wrapper.text()).not.toContain('No terminal sessions are running')
  })

  it('lists nothing as ended when End fails', async () => {
    mocks.endTerminalSession.mockRejectedValueOnce(new Error('boom'))
    const wrapper = await mountSection([session])

    await wrapper.get(END_SESSION).trigger('click')
    await flushPromises()
    dialogEl().querySelectorAll<HTMLButtonElement>('.mf button')[1]!.click()
    await flushPromises()

    expect(wrapper.get('tbody .pill').text()).toBe('detached')
    expect(wrapper.find(END_SESSION).exists()).toBe(true)
  })

  // activity-settings.md § Terminal policy: who may attach to, see and end a session, said on the page.
  it('states who may attach to and end a session', async () => {
    const wrapper = await mountSection([])

    expect(wrapper.find('.set-note').text()).toContain('Only the identity that started a session may attach to it')
  })
})
