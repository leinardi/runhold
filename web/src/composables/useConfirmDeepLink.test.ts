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
import { useConfirmDeepLink } from './useConfirmDeepLink'

const routerMocks = vi.hoisted(() => ({
  query: {} as Record<string, string>,
  replace: vi.fn(),
}))

vi.mock('vue-router', () => ({
  useRoute: () => ({ query: routerMocks.query }),
  useRouter: () => ({ replace: routerMocks.replace }),
}))

// fallow-ignore-next-line vue/one-component-per-file
function mountConsumer(ready: boolean) {
  const onMatch = vi.fn()
  const readyRef = ref(ready)
  mount(
    defineComponent({
      setup() {
        const { watchQueryAction } = useConfirmDeepLink()
        watchQueryAction('confirm', (raw) => (raw === 'restart' ? 'restart' : null), readyRef, onMatch)
        return () => null
      },
    }),
  )
  return { onMatch, readyRef }
}

describe('useConfirmDeepLink', () => {
  it('does nothing when the query param is absent', () => {
    routerMocks.query = {}
    const { onMatch } = mountConsumer(true)
    expect(onMatch).not.toHaveBeenCalled()
    expect(routerMocks.replace).not.toHaveBeenCalled()
  })

  it('does not fire — and does not clear the query — while not ready', () => {
    routerMocks.query = { confirm: 'restart' }
    const { onMatch } = mountConsumer(false)
    expect(onMatch).not.toHaveBeenCalled()
    expect(routerMocks.replace).not.toHaveBeenCalled()
  })

  it('invokes onMatch with the parsed value and strips only the consumed param', () => {
    routerMocks.query = { confirm: 'restart', other: 'kept' }
    const { onMatch } = mountConsumer(true)
    expect(onMatch).toHaveBeenCalledWith('restart')
    expect(routerMocks.replace).toHaveBeenCalledWith({ query: { other: 'kept' } })
  })

  it('strips an unparseable value without invoking onMatch — a bad deep link must not linger', () => {
    routerMocks.query = { confirm: 'not-a-real-action' }
    const { onMatch } = mountConsumer(true)
    expect(onMatch).not.toHaveBeenCalled()
    expect(routerMocks.replace).toHaveBeenCalledWith({ query: {} })
  })
})
