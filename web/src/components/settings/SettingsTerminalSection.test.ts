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
import { mountWithQuery } from '@/test/mountQuery'
import { routerLinkStub } from '@/test/stubs'
import type { TerminalSession } from '@/api/terminal'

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

const END_SESSION = 'button[aria-label^="End the terminal session on"]'

async function mountSection(sessions: TerminalSession[]) {
  mocks.listTerminalSessions.mockResolvedValue({ items: sessions, total: sessions.length })
  const wrapper = mountWithQuery(SettingsTerminalSection, { stubs: { RouterLink: routerLinkStub } })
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

  it('labels the end action with a word, and names the container it ends', async () => {
    const button = (await mountSection([session])).get(END_SESSION)

    expect(button.text()).toBe('End session')
    expect(button.attributes('aria-label')).toBe('End the terminal session on qbittorrent')
  })

  it('names a container without a name by its short ID', async () => {
    const wrapper = await mountSection([{ ...session, containerName: '' }])

    expect(wrapper.get(END_SESSION).attributes('aria-label')).toBe('End the terminal session on deadbeef1234')
  })

  it('confirms in the revoke layout: the container in bold and the consequences as steps', async () => {
    const wrapper = await mountSection([session])

    await wrapper.get(END_SESSION).trigger('click')
    await flushPromises()

    const el = dialogEl()
    expect(el.classList.contains('confirm--wide')).toBe(true)
    expect(el.querySelector('strong')?.textContent).toBe('qbittorrent')
    expect(el.textContent).toContain('and asks its node agent to detach')

    const steps = [...el.querySelectorAll('.md-steps li')]
    expect(steps).toHaveLength(3)
    expect([...el.querySelectorAll('.md-steps li b')].map((b) => b.textContent)).toEqual([
      'The Runhold session ends, and the node agent is asked to detach from it.',
      'Declared configuration is untouched.',
    ])
    expect(steps[2]!.textContent).toMatch(/audit log/)

    // The old coloured consequence list is gone from this dialog.
    expect(el.querySelector('.pf-consequences')).toBeNull()
  })
})
