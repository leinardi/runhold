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
import { mount } from '@vue/test-utils'
import type { Workload } from '@/api/workloads'
import { makeTestI18n } from '@/test/i18n'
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

const workload = {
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
} as unknown as Workload

const passThrough = { template: '<div><slot /></div>' }

function mountDialog(target: Workload | null = workload) {
  return mount(ComposeRefreshDialog, {
    props: { open: true, workload: target },
    global: {
      plugins: [makeTestI18n()],
      stubs: {
        AlertDialog: passThrough,
        AlertDialogContent: passThrough,
        AlertDialogHeader: passThrough,
        AlertDialogTitle: passThrough,
        AlertDialogDescription: passThrough,
        AlertDialogFooter: passThrough,
        AlertDialogCancel: { template: '<button class="cancel"><slot /></button>' },
        AlertDialogAction: { template: '<button class="confirm"><slot /></button>' },
      },
    },
  })
}

describe('ComposeRefreshDialog', () => {
  // Per edge-cases §15.8 the preflight shows the command rather than describing it, and it must be
  // the one the node reported — an approximation would authorize one operation and run another.
  it('shows the reported argv element for element, in order', () => {
    const parts = mountDialog()
      .get('[data-testid="compose-refresh-command"]')
      .findAll('span')
      .map((span) => span.text())

    expect(parts).toEqual(command)
  })

  it('names the project, the instance count, the node and the running digest', () => {
    const text = mountDialog().text()

    expect(text).toContain('Refresh digest for web?')
    expect(text).toContain('media')
    expect(text).toContain('2 running instance(s) on pollux')
    expect(text).toContain('jellyfin/jellyfin:10.9')
    expect(text).toContain('sha256:aaaaaaaaa…aaaa')
  })

  // The IaC invariant is the one claim this dialog must never get wrong: a refresh re-resolves a
  // tag through the operator's own files and edits none of them.
  it('states that the declared deployment is not changed', () => {
    expect(mountDialog().text()).toContain('the declared deployment is not changed')
  })

  it('emits confirm and cancel rather than acting itself', async () => {
    const wrapper = mountDialog()

    await wrapper.get('button.confirm').trigger('click')
    await wrapper.get('button.cancel').trigger('click')

    expect(wrapper.emitted('confirm')).toHaveLength(1)
    expect(wrapper.emitted('cancel')).toHaveLength(1)
  })

  // The page renders this dialog before its query resolves; a null workload must not throw.
  it('renders with no workload', () => {
    expect(mountDialog(null).get('[data-testid="compose-refresh-command"]').text()).toBe('')
  })
})
