/*
 * This file is part of Runhold.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * Runhold is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 */

import { describe, expect, it } from 'vitest'
import { flushPromises, type VueWrapper } from '@vue/test-utils'
import type { Service } from '@/api/services'
import { makeService, makeWorkload } from '@/test/fixtures'
import { mountWithI18n } from '@/test/mount'
import { formatDigest } from '@/lib/digest'
import DigestRefreshDialog from './DigestRefreshDialog.vue'
import ConfirmDialog from './confirm/ConfirmDialog.vue'
import WorkloadCardDialogs from './WorkloadCardDialogs.vue'

const runningDigest = `sha256:${'a'.repeat(64)}`
const remoteDigest = `sha256:${'b'.repeat(64)}`

const service = makeService({
  serviceId: 'svc-1',
  name: 'api',
  imageRef: 'registry.example/api:latest',
  imageDigest: runningDigest,
  remoteDigest,
  mode: 'replicated',
  replicasDesired: 3,
  replicasRunning: 3,
  stackName: 'production',
  collectedAt: '2026-08-16T12:00:00Z',
})

// The dialog portals into the body, so the assertions read the document.
async function mountDialog(force = false, target: Service = service): Promise<VueWrapper> {
  const wrapper = mountWithI18n(DigestRefreshDialog, {
    props: { open: true, service: target, force, nodeNames: ['pollux', 'castor'] },
    attach: true,
  })
  await flushPromises()

  return wrapper
}

function text(): string {
  return document.querySelector('.modal')?.textContent ?? ''
}

// The value of the preflight row a label names, so a fact is asserted in the row it belongs to.
function row(label: string): string | undefined {
  return Array.from(document.querySelectorAll('.modal .pf-row'))
    .find((r) => r.querySelector('.pf-k')?.textContent?.trim() === label)
    ?.querySelector('.pf-v')?.textContent?.trim()
}

function button(label: string): HTMLButtonElement {
  return Array.from(document.querySelectorAll<HTMLButtonElement>('.modal .mf button'))
    .find((b) => b.textContent?.trim() === label)!
}

describe('DigestRefreshDialog', () => {
  it('shows exact digest change, task impact, stack label, and IaC scope', async () => {
    const wrapper = await mountDialog()

    expect(text()).toContain('Refresh digest for api?')
    expect(text()).toContain('sha256:aaaaaaaaa…aaaa')
    expect(text()).toContain('sha256:bbbbbbbbb…bbbb')
    expect(text()).toContain('registry.example/api:latest')
    expect(text()).toContain('3 tasks on pollux, castor')
    expect(row('Protected labels')).toBe('com.docker.stack.namespace')
    expect(row('Update policy')).toBeUndefined()
    expect(text()).toContain('No — allowed with confirmation')
    // QA-195: a Swarm service has no Compose files, so the scope line names its definition and stack.
    expect(document.querySelector('.modal .scope')?.textContent?.trim())
      .toBe("Runtime action — Runhold won't change your service definitions, stack files or IaC.")
    // The recommended path: a primary review, with no note.
    expect(wrapper.findComponent(ConfirmDialog).props('kind')).toBe('primary')
    expect(document.querySelector('.modal')?.getAttribute('data-variant')).toBe('review')
    expect(document.querySelector('.md-note')).toBeNull()
  })

  // QA-158: with no cached registry answer, the running digest was labelled Resolved beside a note
  // saying the target is resolved at execution. The Resolved row now says so itself.
  it('says the target is resolved at execution, with one-run policy copy, when not cached', async () => {
    const wrapper = await mountDialog(true, {
      ...service,
      imageRef: 'registry.example/api:1.2.3',
      remoteDigest: null,
      updateState: 'semver-pinned',
    })

    expect(text()).toContain('Force refresh digest for api?')
    // QA-195: the overridden policy has its own row; Protected labels keeps the stack label.
    expect(row('Update policy')).toBe('pinned tag')
    expect(row('Protected labels')).toBe('com.docker.stack.namespace')
    expect(document.querySelector('.modal .scope')?.textContent).not.toContain('Compose files')
    expect(text()).toContain('overriding the policy for this run only')
    expect(document.querySelector('.md-note')?.textContent).toContain('This run only:')
    expect(document.querySelector('.md-note')?.textContent).toContain('the standing policy is not changed')
    expect(document.querySelector('.modal')?.getAttribute('data-variant')).toBe('preflight')
    const rows = [...document.querySelectorAll('.pf-diff .digline')].map((row) => row.textContent?.replace(/\s+/g, ' ').trim())
    expect(rows).toEqual([`Running${formatDigest(service.imageDigest)}`, 'Resolved at execution'])
    expect(text()).toContain('Latest target digest will be resolved from the registry at execution.')
    expect(document.querySelector('.hash.diff')).not.toBeNull()
    expect(document.querySelector('.hash.same')).toBeNull()
    expect(text()).not.toContain('running now')
    button('Force refresh').click()
    button('Cancel').click()
    await flushPromises()

    expect(wrapper.emitted('confirm')).toHaveLength(1)
    expect(wrapper.emitted('cancel')).toHaveLength(1)
  })

  it.each([
    ['monitor-only', 'monitor-only policy; showing status without updating', 'monitor-only'],
    ['disabled', 'update checks disabled by runhold.update=disabled label', 'do-not-auto-update'],
  ])('identifies %s policy from its stable label marker', async (_, reason, expected) => {
    await mountDialog(true, {
      ...service,
      updateState: 'monitor',
      reason,
    })

    expect(row('Update policy')).toBe(expected)
  })

  // A Workload card maps itself in: its project is the stack, its update reason the policy reason,
  // and its resolved node names the nodes the tasks run on.
  it('previews a Workload-shaped target as it previews a service', async () => {
    mountWithI18n(WorkloadCardDialogs, {
      props: {
        dialog: 'forceRefresh',
        workload: makeWorkload({
          name: 'api',
          project: 'production',
          imageRef: 'registry.example/api:1.2.3',
          imageDigest: runningDigest,
          remoteDigest,
          replicasDesired: 2,
          replicasRunning: 2,
          nodes: ['pollux', 'castor'],
          updateState: 'monitor',
          updateReason: 'update checks disabled by runhold.update=disabled label',
        }),
      },
      attach: true,
    })
    await flushPromises()

    expect(text()).toContain('Force refresh digest for api?')
    expect(text()).toContain('registry.example/api:1.2.3')
    expect(text()).toContain('sha256:aaaaaaaaa…aaaa')
    expect(text()).toContain('sha256:bbbbbbbbb…bbbb')
    expect(text()).toContain('2 tasks on pollux, castor')
    expect(row('Update policy')).toBe('do-not-auto-update')
    expect(row('Protected labels')).toBe('com.docker.stack.namespace')
  })

  // QA-195: the card's Swarm restart and remove dialogs said Runhold won't change Compose files.
  it.each(['restart', 'remove'] as const)('words the card %s dialog for a Swarm service', async (dialog) => {
    mountWithI18n(WorkloadCardDialogs, {
      props: { dialog, workload: makeWorkload({ name: 'api', project: 'production', nodes: ['pollux'] }) },
      attach: true,
    })
    await flushPromises()

    expect(document.querySelector('.modal .scope')?.textContent?.trim())
      .toBe("Runtime action — Runhold won't change your service definitions, stack files or IaC.")
  })
})
