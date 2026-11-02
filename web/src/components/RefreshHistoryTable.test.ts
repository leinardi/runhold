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
import { formatDateTime } from '@/composables/useTimeFormat'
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

  // The two outcomes a Compose refresh added are the ones an operator most needs told apart:
  // `partial` means part of the workload moved, `timeout` means nobody knows what happened. Each
  // gets its own chip class and its own explanation rather than being rendered as a bare word.
  it.each([
    ['partial', 'outcome--partial'],
    ['timeout', 'outcome--timeout'],
  ])('renders the %s outcome with its own chip and hint', (outcome, cls) => {
    const run = {
      id: `run-${outcome}`,
      serviceId: 'svc-1',
      imageRef: 'registry.example/api:latest',
      oldDigest: null,
      newDigest: null,
      outcome,
      decision: 'unknown',
      actor: 'scheduler',
      startedAt: '2026-08-16T12:00:00Z',
    } as unknown as RefreshRun
    const wrapper = mount(RefreshHistoryTable, {
      props: { runs: [run] },
      global: { plugins: [makeTestI18n()] },
    })

    const chip = wrapper.get('.outcome-chip')

    expect(chip.text()).toBe(outcome)
    expect(chip.classes()).toContain(cls)
    expect(chip.attributes('title')).toBeTruthy()
  })

  // QA-100: Started reads in the one local format the detail page's absolute times share.
  it('shows when a run started in the local date-time format', () => {
    const run = {
      id: 'run-1', serviceId: 'svc-1', imageRef: 'api:latest', outcome: 'applied', decision: 'applied',
      actor: 'admin', startedAt: '2026-08-16T12:00:00Z',
    } as RefreshRun
    const wrapper = mount(RefreshHistoryTable, { props: { runs: [run] }, global: { plugins: [makeTestI18n()] } })

    expect(wrapper.text()).toContain(formatDateTime('2026-08-16T12:00:00Z'))
  })
})
