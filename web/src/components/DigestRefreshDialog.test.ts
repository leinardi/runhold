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
import type { Service } from '@/api/services'
import { makeTestI18n } from '@/test/i18n'
import DigestRefreshDialog from './DigestRefreshDialog.vue'

const runningDigest = `sha256:${'a'.repeat(64)}`
const remoteDigest = `sha256:${'b'.repeat(64)}`

const service: Service = {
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
}

const passThrough = { template: '<div><slot /></div>' }

function mountDialog(force = false, target: Service = service) {
  return mount(DigestRefreshDialog, {
    props: { open: true, service: target, force, nodeNames: ['pollux', 'castor'] },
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

describe('DigestRefreshDialog', () => {
  it('shows exact digest change, task impact, stack label, and IaC scope', () => {
    const wrapper = mountDialog()

    expect(wrapper.text()).toContain('Refresh digest for api?')
    expect(wrapper.text()).toContain('sha256:aaaaaaaaa…aaaa')
    expect(wrapper.text()).toContain('sha256:bbbbbbbbb…bbbb')
    expect(wrapper.text()).toContain('registry.example/api:latest')
    expect(wrapper.text()).toContain('3 task(s) on pollux, castor')
    expect(wrapper.text()).toContain('com.docker.stack.namespace')
    expect(wrapper.text()).toContain('No — allowed with confirmation')
    expect(wrapper.text()).toContain('Infrastructure as Code will not be changed.')
  })

  it('uses running digest and one-run policy copy when force target is not cached', async () => {
    const wrapper = mountDialog(true, {
      ...service,
      imageRef: 'registry.example/api:1.2.3',
      remoteDigest: null,
      updateState: 'semver-pinned',
    })

    expect(wrapper.text()).toContain('Force refresh digest for api?')
    expect(wrapper.text()).toContain('policy: pinned tag')
    expect(wrapper.text()).toContain('overriding the policy for this run only')
    expect(wrapper.text()).toContain('standing policy are not changed')
    expect(wrapper.text()).not.toContain('Resolved —')
    expect(wrapper.text()).toContain('Latest target digest will be resolved from the registry at execution.')
    expect(wrapper.find('.hash.diff').exists()).toBe(true)
    expect(wrapper.find('.hash.same').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('running now')
    await wrapper.find('button.confirm').trigger('click')
    await wrapper.find('button.cancel').trigger('click')

    expect(wrapper.emitted('confirm')).toHaveLength(1)
    expect(wrapper.emitted('cancel')).toHaveLength(1)
  })

  it.each([
    ['monitor-only', 'monitor-only policy; showing status without updating', 'policy: monitor-only'],
    ['disabled', 'update checks disabled by runhold.update=disabled label', 'policy: do-not-auto-update'],
  ])('identifies %s policy from its stable label marker', (_, reason, expected) => {
    const wrapper = mountDialog(true, {
      ...service,
      updateState: 'monitor',
      reason,
    })

    expect(wrapper.text()).toContain(expected)
  })
})
