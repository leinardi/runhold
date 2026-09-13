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

import { describe, it, expect } from 'vitest'
import { ref } from 'vue'
import { ScrollText } from '@lucide/vue'
import type { ActionDef, ActionReasonCode } from '@/actions/actionDefs'
import { useActionGate } from './useActionGate'

interface Ctx { offline: boolean }

const defs: ActionDef<string, Ctx>[] = [
  {
    id: 'logs',
    labelKey: 'logs',
    icon: ScrollText,
    kind: 'runtime',
    queryValue: 'logs',
    blockedReason: (_target, ctx): ActionReasonCode | undefined => (ctx.offline ? 'agentOffline' : undefined),
  },
]

describe('useActionGate', () => {
  it('follows the def as the context changes', () => {
    const offline = ref(false)
    const gate = useActionGate(defs, () => 'svc-1', () => ({ offline: offline.value }))('logs')

    expect(gate.def.id).toBe('logs')
    expect(gate.blocked.value).toBe(false)
    expect(gate.reasonCode.value).toBeUndefined()

    offline.value = true

    expect(gate.blocked.value).toBe(true)
    expect(gate.reasonCode.value).toBe('agentOffline')
  })

  it('leaves the wording to the caller', () => {
    const offline = ref(true)
    const gate = useActionGate(defs, () => 'svc-1', () => ({ offline: offline.value }))(
      'logs',
      (code) => (code === 'agentOffline' ? 'Agent is offline' : undefined),
    )

    expect(gate.reason.value).toBe('Agent is offline')

    offline.value = false

    expect(gate.reason.value).toBeUndefined()
  })

  it('has no reason text without a reasonFor', () => {
    const gate = useActionGate(defs, () => 'svc-1', () => ({ offline: true }))('logs')

    expect(gate.reason.value).toBeUndefined()
  })

  it('refuses an action id the catalog does not define', () => {
    expect(() => useActionGate(defs, () => 'svc-1', () => ({ offline: false }))('restart')).toThrow('unknown action: restart')
  })
})
