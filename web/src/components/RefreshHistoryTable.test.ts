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
import type { RefreshRun } from '@/api/services'
import { makeTestI18n } from '@/test/i18n'
import RefreshHistoryTable from './RefreshHistoryTable.vue'

describe('RefreshHistoryTable', () => {
  it('renders compact digests with distinguishing tails', () => {
    const run = {
      id: 'run-1',
      serviceId: 'svc-1',
      imageRef: 'registry.example/api:latest',
      oldDigest: `sha256:${'a'.repeat(60)}beef`,
      newDigest: `sha256:${'a'.repeat(60)}cafe`,
      outcome: 'applied',
      decision: 'applied',
      actor: 'admin',
      startedAt: '2026-08-16T12:00:00Z',
    } as RefreshRun
    const wrapper = mount(RefreshHistoryTable, {
      props: { runs: [run] },
      global: { plugins: [makeTestI18n()] },
    })

    expect(wrapper.text()).toContain('sha256:aaaaaaaaa…beef')
    expect(wrapper.text()).toContain('sha256:aaaaaaaaa…cafe')
  })
})
