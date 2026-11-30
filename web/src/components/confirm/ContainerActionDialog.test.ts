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
import { flushPromises, type VueWrapper } from '@vue/test-utils'
import type { Container } from '@/api/containers'
import { makeContainer } from '@/test/fixtures'
import { mountWithI18n } from '@/test/mount'
import ContainerActionDialog, { type ContainerAction } from './ContainerActionDialog.vue'

const standalone = makeContainer({ containerId: 'c-1', name: 'scratch', status: 'running' })
const swarmTask = makeContainer({ containerId: 'c-2', name: 'api.1.abc', serviceId: 'svc-1', status: 'running' })
const compose = makeContainer({
  containerId: 'c-3',
  name: 'media-web-1',
  composeProject: 'media',
  composeService: 'web',
  status: 'exited',
  startedAt: '2026-01-01T00:00:00Z',
})

async function mountDialog(
  action: ContainerAction,
  container: Container,
  extra: Record<string, unknown> = {},
): Promise<VueWrapper> {
  const wrapper = mountWithI18n(ContainerActionDialog, {
    props: { open: true, action, container, workloadName: 'api', nodeName: 'pollux', ...extra },
    attach: true,
  })
  await flushPromises()

  return wrapper
}

function modal(): HTMLElement {
  return document.querySelector<HTMLElement>('.modal')!
}

function confirmButton(): HTMLButtonElement {
  const buttons = document.querySelectorAll<HTMLButtonElement>('.modal .mf button')

  return buttons[buttons.length - 1]!
}

describe('ContainerActionDialog', () => {
  // QA-197: Stop is offered on a paused container, which is live: its preflight says it is paused
  // now rather than when it last started.
  it('reads a paused container as paused now in the stop preflight', async () => {
    const wrapper = await mountDialog('stop', makeContainer({ containerId: 'c-4', name: 'held', status: 'paused', startedAt: '2026-01-01T00:00:00Z' }))

    expect(modal().textContent).toContain('paused now')
    expect(modal().textContent).not.toContain('ago')
    wrapper.unmount()
  })

  it('restarts as a primary confirm with no preflight', async () => {
    await mountDialog('restart', standalone)

    expect(modal().dataset.variant).toBe('confirm')
    expect(modal().getAttribute('role')).toBe('dialog')
    expect(document.querySelector('.preflight')).toBeNull()
    expect(confirmButton().textContent?.trim()).toBe('Restart container')
  })

  // A standalone container has no Compose files or IaC, so its scope line names none, as the
  // instance confirmation for the same container does (QA-100).
  it('words the scope line for a standalone container without Compose files', async () => {
    const wrapper = await mountDialog('restart', standalone)

    expect(document.querySelector('.modal .scope')?.textContent).toContain('nothing declares a standalone container')
    expect(document.querySelector('.modal .scope')?.textContent).not.toContain('Compose files')
    wrapper.unmount()

    const composeWrapper = await mountDialog('restart', compose, { workloadName: 'web' })
    expect(document.querySelector('.modal .scope')?.textContent).toContain('Compose files')
    composeWrapper.unmount()
  })

  it.each(['stop', 'remove'] as const)('%s is a danger preflight', async (action) => {
    await mountDialog(action, compose, { workloadName: 'web' })

    expect(modal().dataset.variant).toBe('preflight')
    expect(modal().getAttribute('role')).toBe('alertdialog')
    expect(document.querySelector('.preflight')?.textContent).toContain('Used by')
    expect(document.querySelector('.preflight')?.textContent).toContain('web · node pollux')
  })

  // A standalone container is its own workload; "Used by scratch" on scratch's own dialog says the
  // container uses itself (QA-49). Its node stays: it is what tells two same-named containers apart.
  it.each([
    ['a standalone container', standalone, 'scratch'],
    ['a container named as its own workload', compose, 'media-web-1'],
  ] as const)('names only the node for %s', async (_label, container, workloadName) => {
    await mountDialog('remove', container, { workloadName })

    const preflight = document.querySelector('.preflight')?.textContent ?? ''
    expect(preflight).toContain('node pollux')
    expect(preflight).not.toContain(`${workloadName} ·`)
  })

  it('names nothing for a standalone container whose node is unknown', async () => {
    await mountDialog('remove', standalone, { workloadName: 'scratch', nodeName: null })

    expect(document.querySelector('.preflight')?.textContent).not.toContain('Used by')
  })

  it.each([
    ['restart', 'Usually not the right action.', 'Restart the service api instead'],
    ['stop', 'Discouraged.', 'to keep api at its desired replica count'],
    ['remove', 'Rarely useful.', 'Remove the service from Workload Detail'],
  ] as const)('steers a Swarm task %s to the service with a warn note', async (action, lead, text) => {
    await mountDialog(action, swarmTask)
    const note = document.querySelector('.md-note')

    expect(note?.classList.contains('warn')).toBe(true)
    expect(note?.querySelector('b')?.textContent).toBe(lead)
    expect(note?.textContent).toContain(text)
  })

  // QA-124: a direct restart restarts the container in place. Swarm keeps the task and does not
  // reconcile the service, so the dialog must not promise a recreated task.
  it('says a Swarm task restart is in place and leaves the service alone', async () => {
    await mountDialog('restart', swarmTask)

    expect(modal().textContent).toContain('Restarts this container in place. Swarm keeps the task, and the service api is not reconciled')
    expect(modal().textContent).not.toContain('Swarm recreates the task to reconcile')
  })

  it.each(['restart', 'stop', 'remove'] as const)('discourages nothing on a standalone %s', async (action) => {
    await mountDialog(action, standalone)

    expect(document.querySelector('.md-note')).toBeNull()
  })

  it('tells a Compose container that Compose may recreate it', async () => {
    await mountDialog('remove', compose)

    expect(modal().textContent).toContain('Compose or your IaC may recreate it on the next apply.')
    expect(modal().textContent).toContain('com.docker.compose.project')
  })

  it('blocks a protected removal, and offers the override to an admin', async () => {
    const wrapper = await mountDialog('remove', standalone, { protected: true, canOverride: true })

    expect(confirmButton().getAttribute('aria-disabled')).toBe('true')
    expect(modal().textContent).toContain('runhold.prune.protect=true')
    document.querySelector<HTMLInputElement>('.pf-override input')!.click()
    await flushPromises()
    confirmButton().click()
    await flushPromises()

    expect(wrapper.emitted('confirm')).toEqual([[true]])
  })

  it('offers a viewer no override on a protected removal', async () => {
    await mountDialog('remove', standalone, { protected: true, canOverride: false })

    expect(document.querySelector('.pf-override')).toBeNull()
    expect(confirmButton().getAttribute('aria-disabled')).toBe('true')
  })

  it('never lets the override clear a hard block, even on a protected container', async () => {
    await mountDialog('remove', standalone, {
      protected: true,
      canOverride: true,
      blocked: { reason: 'safety unknown' },
    })

    expect(document.querySelector('.pf-override')).toBeNull()
    expect(confirmButton().getAttribute('aria-disabled')).toBe('true')
  })

  it('does not carry the protect label onto a stop', async () => {
    await mountDialog('stop', standalone, { protected: true, canOverride: true })

    expect(confirmButton().getAttribute('aria-disabled')).toBeNull()
    expect(document.querySelector('.pf-override')).toBeNull()
  })

  // One dialog lives as long as the page, and the page is reused when the route moves to another
  // container: the steer has to follow the container it is now about, both ways.
  it('follows the container when the same dialog is reused for another', async () => {
    const wrapper = await mountDialog('restart', swarmTask)
    expect(document.querySelector('.md-note.warn')).not.toBeNull()

    await wrapper.setProps({ container: standalone })
    expect(document.querySelector('.md-note')).toBeNull()

    await wrapper.setProps({ container: swarmTask })
    expect(document.querySelector('.md-note.warn')?.textContent).toContain('Usually not the right action.')
  })
})
