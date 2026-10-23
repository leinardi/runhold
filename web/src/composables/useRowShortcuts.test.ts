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

import { describe, it, expect, vi } from 'vitest'
import { defineComponent, ref } from 'vue'
import { mount } from '@vue/test-utils'
import type { Workload } from '@/api/workloads'
import { makeTestI18n } from '@/test/i18n'
import { useWorkloadRowActions } from './useRowShortcuts'

vi.mock('vue-router', () => ({
  useRouter: () => ({ push: vi.fn() }),
}))
vi.mock('@/composables/useSession', () => ({
  useSession: () => ({ isAdmin: ref(true), isSessionPending: ref(false) }),
}))

const workload = {
  id: 'svc-1',
  type: 'swarm',
  name: 'api',
  stale: false,
  rolloutState: null,
  replicasRunning: 0,
} as unknown as Workload

// A list row's letters read the same running count as the card and the detail page, so a workload
// running nothing has its Terminal letter blocked for the same reason.
describe('useWorkloadRowActions', () => {
  it('carries the running count into the gate, so Terminal is blocked with nothing running', () => {
    let actions!: ReturnType<typeof useWorkloadRowActions>

    mount(defineComponent({
      setup() {
        actions = useWorkloadRowActions(() => [workload])
      },
      template: '<div/>',
    }), { global: { plugins: [makeTestI18n()] } })

    const row = actions.resolve('svc-1')!
    const terminal = actions.defs.find((def) => def.id === 'terminal')!

    expect(row.ctx.replicasRunning).toBe(0)
    expect(terminal.blockedReason(row.target, row.ctx)).toBe('noRunningTask')
  })
})
