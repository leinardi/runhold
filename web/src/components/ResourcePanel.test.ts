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

import { describe, it, expect, vi, beforeEach } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import ResourcePanel from './ResourcePanel.vue'
import type { ResourceTab, ResourceTarget } from '@/lib/runtimePanelTarget'
import { mountWithQuery } from '@/test/mountQuery'
import { routerLinkStub } from '@/test/stubs'
import { useShortcutContext, __resetShortcutContext } from '@/composables/useShortcutContext'

const inspectMocks = vi.hoisted(() => ({
  network: vi.fn(() => Promise.resolve({ Name: 'used-net', Driver: 'bridge' })),
  volume: vi.fn(() => Promise.resolve({ Name: 'data' })),
  secret: vi.fn(() => Promise.resolve({ Spec: { Name: 'db-password' } })),
  config: vi.fn(() => Promise.resolve({ Spec: { Name: 'nginx-conf' } })),
  image: vi.fn(() => Promise.resolve({ imageRef: 'registry.example/app:1.0.0' })),
}))

vi.mock('@/api/swarmResources', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/swarmResources')>()),
  inspectNetwork: inspectMocks.network,
  inspectConfig: inspectMocks.config,
  inspectSecret: inspectMocks.secret,
}))

vi.mock('@/api/volumes', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/volumes')>()),
  inspectVolume: inspectMocks.volume,
}))

vi.mock('@/api/images', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/images')>()),
  getImage: inspectMocks.image,
}))

function target(overrides: Partial<ResourceTarget> = {}): ResourceTarget {
  return {
    kind: 'network',
    id: 'net-1',
    name: 'used-net',
    subline: 'bridge',
    consumers: [
      { type: 'service', id: 'svc-1', name: 'api' },
      { type: 'container', id: 'ctr-1', name: 'web' },
    ],
    safeToRemove: 'in-use',
    unknownReason: null,
    ...overrides,
  }
}

function mountDrawer(props: { target: ResourceTarget, mode: ResourceTab }) {
  return mountWithQuery(ResourcePanel, {
    props: { resource: props.target, tab: props.mode, workspace: null },
    attach: true,
    stubs: { RouterLink: routerLinkStub },
  })
}

// The panel is attached to the document so its shortcut owner is connected; assertions read the
// document the way an operator would.
function text(): string {
  return document.body.textContent ?? ''
}

describe('ResourcePanel', () => {
  beforeEach(() => {
    for (const mock of Object.values(inspectMocks)) mock.mockClear()
  })

  it('lists each consumer with a link to it', async () => {
    mountDrawer({ target: target(), mode: 'consumers' })
    await flushPromises()

    const links = [...document.querySelectorAll<HTMLAnchorElement>('.rescon__row')]
    expect(links.map((link) => link.getAttribute('href')))
      .toEqual(['/workloads/svc-1', '/containers/ctr-1'])
    expect(text()).toContain('api')
    expect(text()).toContain('web')
  })

  // A Compose project is listed only while none of its containers lists the resource — a stopped
  // project's network — so there is no container to open: the link is the project's workloads.
  it('labels a Compose project consumer and links to its workloads', async () => {
    mountDrawer({
      target: target({ consumers: [{ type: 'compose-project', id: 'agent-1/media stack', name: 'media stack' }] }),
      mode: 'consumers',
    })
    await flushPromises()

    const links = [...document.querySelectorAll<HTMLAnchorElement>('.rescon__row')]
    expect(links.map((link) => link.getAttribute('href'))).toEqual(['/workloads?project=media%20stack'])
    expect(links[0]!.querySelector('.rescon__type')!.textContent).toBe('Compose project')
  })

  // An image is never removed from the Images tab, so its footer cannot promise that removal stays
  // blocked; every other kind keeps that promise.
  it.each([
    { kind: 'image' as const, shown: 'Runhold does not remove images', hidden: 'removal stays blocked' },
    { kind: 'network' as const, shown: 'removal stays blocked', hidden: 'Runhold does not remove images' },
  ])('gives the $kind consumer list its own footer', async ({ kind, shown, hidden }) => {
    mountDrawer({ target: target({ kind }), mode: 'consumers' })
    await flushPromises()

    const footer = document.querySelector('.rescon__foot')!.textContent ?? ''
    expect(footer).toContain(shown)
    expect(footer).not.toContain(hidden)
  })

  // The controller attributes a Swarm task's container to its service, so a network that service's
  // task is attached to arrives as one consumer. The heading counts what the list shows — one
  // consumer, linked to the service rather than to its task.
  it('counts a service and its task container as the one workload they are', async () => {
    mountDrawer({
      target: target({ consumers: [{ type: 'service', id: 'svc-1', name: 'api' }] }),
      mode: 'consumers',
    })
    await flushPromises()

    expect(text()).toContain('1 consumer uses this network')
    const links = [...document.querySelectorAll<HTMLAnchorElement>('.rescon__row')]
    expect(links.map((link) => link.getAttribute('href'))).toEqual(['/workloads/svc-1'])
  })

  // An inspect is a round trip to a node. Opening the panel to read the consumer list should not
  // cost one, so nothing is fetched until the Inspect tab is actually shown.
  it('fetches nothing until the Inspect tab is opened', async () => {
    const wrapper = mountDrawer({ target: target(), mode: 'consumers' })
    await flushPromises()

    expect(inspectMocks.network).not.toHaveBeenCalled()

    const inspectTab = [...document.querySelectorAll<HTMLElement>('.runtime-tab')]
      .find((tab) => tab.textContent?.trim() === 'Inspect')!
    inspectTab.click()
    await flushPromises()

    expect(inspectMocks.network).toHaveBeenCalledWith('net-1', expect.anything())
    expect(text()).toContain('"Driver": "bridge"')

    wrapper.unmount()
  })

  it('names the node when inspecting a volume, whose name alone is not an identity', async () => {
    mountDrawer({
      target: target({ kind: 'volume', id: 'data', name: 'data', agentId: 'agent-1' }),
      mode: 'inspect',
    })
    await flushPromises()

    expect(inspectMocks.volume).toHaveBeenCalledWith('data', 'agent-1', expect.anything())
  })

  // The list may simply be missing entries under `unknown`, so it is context, not a verdict — and
  // the panel must never present "affects nothing" on evidence nobody could complete.
  it('warns instead of claiming an all-clear when the evidence is incomplete', async () => {
    mountDrawer({
      target: target({
        consumers: [],
        safeToRemove: 'unknown',
        unknownReason: 'agent "agent-1" has no fresh, complete container inventory',
      }),
      mode: 'consumers',
    })
    await flushPromises()

    expect(text()).toContain('no fresh, complete container inventory')
    expect(text()).not.toContain('affects nothing that is running')
  })

  it('states the all-clear only when the evidence was complete', async () => {
    mountDrawer({ target: target({ consumers: [], safeToRemove: 'safe' }), mode: 'consumers' })
    await flushPromises()

    expect(text()).toContain('No consumers.')
    expect(text()).toContain('affects nothing that is running')
  })

  it('says a secret inspect carries metadata only', async () => {
    mountDrawer({ target: target({ kind: 'secret', id: 'sec-1', name: 'db-password' }), mode: 'inspect' })
    await flushPromises()

    expect(text()).toContain('Docker never returns a secret')
  })

  // Docker has no cluster-wide image inspect, so this tab shows Runhold's record and says so
  // rather than presenting it as a daemon document.
  it('labels an image inspect as Runhold\'s own record', async () => {
    mountDrawer({
      target: target({ kind: 'image', id: 'registry.example/app:1.0.0', name: 'registry.example/app:1.0.0' }),
      mode: 'inspect',
    })
    await flushPromises()

    expect(inspectMocks.image).toHaveBeenCalled()
    expect(text()).toContain('not a daemon document')
  })

  // The resource panel shares the runtime panel's frame, so it gains the same keys: Esc closes it
  // and F toggles full screen.
  it('closes on Esc and toggles full screen on F', async () => {
    __resetShortcutContext()
    const wrapper = mountDrawer({ target: target(), mode: 'consumers' })
    await flushPromises()

    expect(useShortcutContext().toggleFullScreen()).toBe(true)
    await flushPromises()
    expect(wrapper.find('.rpanel.full').exists()).toBe(true)

    // The first Esc leaves the full screen the operator chose; the second closes.
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await flushPromises()
    expect(wrapper.find('.rpanel.full').exists()).toBe(false)
    expect(wrapper.emitted('close')).toBeUndefined()

    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    expect(wrapper.emitted('close')).toHaveLength(1)

    wrapper.unmount()
  })

  // QA-129: the list holds containers, services and Compose projects alike, so the heading counts
  // consumers rather than calling them all workloads that declare the object.
  it('counts the rows as consumers, whatever kind each is', async () => {
    mountDrawer({
      target: target({ consumers: [
        { type: 'service', id: 'svc-1', name: 'api' },
        { type: 'container', id: 'ctr-1', name: 'scratch' },
      ] }),
      mode: 'consumers',
    })
    await flushPromises()

    expect(text()).toContain('2 consumers use this network')
    expect(document.querySelector('.rescon__head')!.textContent).not.toContain('declare')
  })
})
