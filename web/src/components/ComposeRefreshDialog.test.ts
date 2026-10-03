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
import type { Workload } from '@/api/workloads'
import { makeWorkload } from '@/test/fixtures'
import { mountWithI18n } from '@/test/mount'
import ComposeRefreshDialog from './ComposeRefreshDialog.vue'

const runningDigest = `sha256:${'a'.repeat(64)}`

// The argv the node reported, exactly as internal/composecli builds it. The dialog exists to show
// this, so the fixture is the real shape rather than a placeholder.
const command = [
  '/usr/local/lib/docker/cli-plugins/docker-compose',
  '--project-name', 'media',
  '--project-directory', '/srv/compose/media',
  '--file', '/srv/compose/media/compose.yaml',
  'up', '--detach', '--pull', 'always', '--no-deps', '--no-build',
  '--scale', 'web=2',
  'web',
]

const workload = makeWorkload({
  id: 'cmp_media_web',
  type: 'compose',
  name: 'web',
  project: 'media',
  status: 'running',
  replicasRunning: 2,
  replicasDesired: 2,
  imageRef: 'jellyfin/jellyfin:10.9',
  imageDigest: runningDigest,
  imageState: 'uniform',
  refreshBlockedReason: null,
  refreshCommand: command,
  flags: [],
  nodes: ['pollux'],
  agentIds: ['agent-1'],
  stale: false,
  protected: false,
  createdAt: null,
})

// The dialog portals into the body, so the assertions read the document.
async function mountDialog(target: Workload | null = workload): Promise<VueWrapper> {
  const wrapper = mountWithI18n(ComposeRefreshDialog, {
    props: { open: true, workload: target },
    attach: true,
  })
  await flushPromises()

  return wrapper
}

function text(): string {
  return document.querySelector('.modal')?.textContent ?? ''
}

function commandEl(): HTMLElement {
  return document.querySelector<HTMLElement>('[data-testid="compose-refresh-command"]')!
}

function button(label: string): HTMLButtonElement {
  return Array.from(document.querySelectorAll<HTMLButtonElement>('.modal .mf button'))
    .find((b) => b.textContent?.trim() === label)!
}

describe('ComposeRefreshDialog', () => {
  // Per edge-cases §15.8 the preflight shows the command rather than describing it, and it must be
  // the one the node reported — an approximation would authorize one operation and run another.
  it('shows the reported argv element for element, in order', async () => {
    await mountDialog()
    const parts = Array.from(commandEl().querySelectorAll('span')).map((span) => span.textContent)

    expect(parts).toEqual(command)
  })

  // The command is what the confirm authorizes, so it is the last of the rows — directly above the
  // verdict, which always closes the preflight.
  it('is a primary review whose last row before the verdict is the command', async () => {
    await mountDialog()
    const rows = Array.from(document.querySelectorAll('.preflight > .pf-row'))

    expect(document.querySelector('.modal')?.getAttribute('data-variant')).toBe('review')
    expect(document.querySelector('.modal')?.getAttribute('role')).toBe('dialog')
    expect(rows[rows.length - 2]!.contains(commandEl())).toBe(true)
    expect(rows[rows.length - 1]!.querySelector('.pf-k')?.textContent).toBe('Blocked?')
  })

  it('names the project, the instance count, the node and the running digest', async () => {
    await mountDialog()

    expect(text()).toContain('Refresh digest for web?')
    expect(text()).toContain('media')
    expect(text()).toContain('2 running instance(s) on pollux')
    expect(text()).toContain('jellyfin/jellyfin:10.9')
    expect(text()).toContain('sha256:aaaaaaaaa…aaaa')
  })

  // The IaC invariant is the one claim this dialog must never get wrong: a refresh re-resolves a
  // tag through the operator's own files and edits none of them.
  it('states that the Compose files and IaC are not changed', async () => {
    await mountDialog()

    expect(document.querySelector('.scope')?.textContent)
      .toContain("Runtime action — Runhold won't change your Compose files or IaC.")
  })

  it('emits confirm and cancel rather than acting itself', async () => {
    const wrapper = await mountDialog()

    button('Refresh digest').click()
    button('Cancel').click()
    await flushPromises()

    expect(wrapper.emitted('confirm')).toHaveLength(1)
    expect(wrapper.emitted('cancel')).toHaveLength(1)
  })

  // The page renders this dialog before its query resolves; a null workload must not throw.
  it('renders with no workload', async () => {
    await mountDialog(null)

    expect(commandEl().textContent).toBe('')
  })
})
