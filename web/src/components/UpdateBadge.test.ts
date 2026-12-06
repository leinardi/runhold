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

import { describe, expect, it, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { defineComponent, h } from 'vue'
import UpdateBadge from './UpdateBadge.vue'
import { makeTestI18n } from '@/test/i18n'
import type { ReleaseInfo } from '@/lib/releaseStatus'

// WorkloadCard.vue and ContainerCard.vue wrap their whole card in role="button" with @click and
// @keydown handlers that navigate to the detail page on click, Enter, or Space. UpdateBadge is a
// focusable, hover/focus-activated tooltip trigger nested inside those cards — without its own
// propagation guard, a keyboard user pressing Enter/Space to read the tooltip (or a mouse user
// just clicking it) would instead navigate away.
function mountBadgeInsideCard() {
  const navigate = vi.fn()

  const Card = defineComponent({
    setup() {
      function onKeydown(evt: KeyboardEvent) {
        if (evt.key === 'Enter' || evt.key === ' ') {
          evt.preventDefault()
          navigate()
        }
      }

      return () => h(
        'div',
        { role: 'button', tabindex: 0, onClick: navigate, onKeydown },
        [h(UpdateBadge, {
          updateStatus: 'no-credential',
          reason: 'no credential configured for "ghcr.io"',
        })],
      )
    },
  })

  const wrapper = mount(Card, { global: { plugins: [makeTestI18n()] } })

  return { wrapper, navigate }
}

// A major-available release, as the API reports it; each case sets the versions it is about.
function release(over: Partial<ReleaseInfo>): ReleaseInfo {
  return { status: 'major-available', candidates: [], policySource: 'default', ...over } as ReleaseInfo
}

function mountBadge(props: Record<string, unknown>) {
  return mount(UpdateBadge, { props, global: { plugins: [makeTestI18n()] } })
}

describe('UpdateBadge major-available', () => {
  it('renders the state label on its own when no versions are given', () => {
    const wrapper = mountBadge({ updateStatus: 'major-available' })

    expect(wrapper.find('.update-badge').text()).toBe('Major available')
  })

  // The two versions are what makes this badge worth reading: "a newer major exists" is only
  // actionable once an operator can see which one they are on and which one to move to.
  it('names both versions when the caller has them', () => {
    const wrapper = mountBadge({ updateStatus: 'major-available', release: release({ runningTag: '5.1.4', latestMajor: '6.0.0' }) })

    expect(wrapper.find('.update-badge').text()).toBe('Major available — 5.1.4 → 6.0.0')
  })

  it('keeps the plain label when only one end of the range is known', () => {
    const wrapper = mountBadge({ updateStatus: 'major-available', release: release({ runningTag: '5.1.4' }) })

    expect(wrapper.find('.update-badge').text()).toBe('Major available')
  })

  // badges.md is explicit that this state is neutral rather than violet: the violet --release
  // family is for release-awareness pills and banners, whereas in the update column the outcome is
  // "Runhold will not act", which reads neutral.
  it('is neutral, not the violet release family', () => {
    const wrapper = mountBadge({ updateStatus: 'major-available' })

    const badge = wrapper.find('.update-badge')
    expect(badge.classes()).toContain('update--muted')
    expect(badge.classes()).not.toContain('update--release')
  })

  it('renders an icon distinct from the applicable-update badge', () => {
    const major = mountBadge({ updateStatus: 'major-available' })
    const available = mountBadge({ updateStatus: 'update-available' })

    const majorIcon = major.find('.update-badge svg').classes().join(' ')
    const availableIcon = available.find('.update-badge svg').classes().join(' ')

    expect(majorIcon).not.toBe(availableIcon)
  })
})

// QA-172 (Q-1): an image whose running digest could not be read is not "Update available": it
// reads Unknown, neutral, since nothing failed and nothing was compared.
// The Images table holds its badges to one line: there the Release column beside it already names
// the newer version, so the range moves to the tooltip and the long auth label takes its short form.
describe('UpdateBadge compact', () => {
  it('shows the state label without the version range', () => {
    const wrapper = mountBadge({ updateStatus: 'major-available', compact: true, release: release({ runningTag: '5.1.4', latestMajor: '6.0.0' }) })

    expect(wrapper.find('.update-badge').text()).toBe('Major available')
  })

  it.each(['auth-failed', 'registry-auth'])('shortens the %s label', (updateStatus) => {
    expect(mountBadge({ updateStatus, compact: true }).find('.update-badge').text()).toBe('Auth failed')
    expect(mountBadge({ updateStatus }).find('.update-badge').text()).toBe('Registry auth failed')
  })
})

describe('UpdateBadge unknown', () => {
  it('renders Unknown, neutral, never as an available update', () => {
    const wrapper = mountBadge({ updateStatus: 'unknown', reason: 'running digest could not be read, so nothing was compared' })

    const badge = wrapper.find('.update-badge')
    expect(badge.text()).toBe('Unknown')
    expect(badge.classes()).toContain('update--muted')
    expect(badge.classes()).not.toContain('update--warn')
  })
})

// A locally built image is not a registry failure: no registry holds it, so it reads Local image,
// neutral, never "No credential".
describe('UpdateBadge local-image', () => {
  it('renders Local image, neutral, never as a registry failure', () => {
    const wrapper = mountBadge({ updateStatus: 'local-image' })

    const badge = wrapper.find('.update-badge')
    expect(badge.text()).toBe('Local image')
    expect(badge.classes()).toContain('update--muted')
    expect(badge.classes()).not.toContain('update--danger')
  })
})

describe('UpdateBadge event propagation inside a clickable card', () => {
  it('does not trigger card navigation on click', async () => {
    const { wrapper, navigate } = mountBadgeInsideCard()

    await wrapper.find('.update-badge').trigger('click')

    expect(navigate).not.toHaveBeenCalled()
  })

  it('does not trigger card navigation on Enter', async () => {
    const { wrapper, navigate } = mountBadgeInsideCard()

    await wrapper.find('.update-badge').trigger('keydown', { key: 'Enter' })

    expect(navigate).not.toHaveBeenCalled()
  })

  it('does not trigger card navigation on Space', async () => {
    const { wrapper, navigate } = mountBadgeInsideCard()

    await wrapper.find('.update-badge').trigger('keydown', { key: ' ' })

    expect(navigate).not.toHaveBeenCalled()
  })

  // A focusable element with no native button semantics still gets the browser's default
  // Space-scrolls-the-page behavior unless preventDefault() is called — stopPropagation alone
  // (which is all Enter needs, since Enter has no such default action) is not enough for Space.
  // vue-test-utils' trigger() doesn't hand back the dispatched event, so dispatch one directly.
  it('prevents the default Space action (page scroll)', () => {
    const { wrapper } = mountBadgeInsideCard()

    const evt = new KeyboardEvent('keydown', { key: ' ', cancelable: true, bubbles: true })
    wrapper.find('.update-badge').element.dispatchEvent(evt)

    expect(evt.defaultPrevented).toBe(true)
  })
})

// viewports.md: a long press is the mobile substitute for hover on a badge whose whole point is the
// explanation it carries. The press ends in a click, and a tooltip that closed on that click would
// flash and vanish — which is why the trigger does not close it.
describe('UpdateBadge long press', () => {
  it('opens the explanation on a held press and keeps it open when the finger lifts', async () => {
    vi.useFakeTimers()

    const wrapper = mount(UpdateBadge, {
      props: { updateStatus: 'major-available' },
      global: { plugins: [makeTestI18n()] },
      attachTo: document.body,
    })

    const badge = wrapper.get('.update-badge')
    badge.element.dispatchEvent(Object.assign(new Event('pointerdown', { bubbles: true }), {
      pointerType: 'touch', clientX: 0, clientY: 0,
    }))

    // Nothing yet: a tap is not a press.
    vi.advanceTimersByTime(100)
    expect(document.body.textContent).not.toContain('informational')

    vi.advanceTimersByTime(600)
    vi.useRealTimers()
    await flushPromises()

    expect(document.body.textContent).toContain('informational')

    // The click the browser dispatches when the finger lifts must not take it away again.
    badge.element.dispatchEvent(Object.assign(new Event('pointerup', { bubbles: true }), {
      pointerType: 'touch',
    }))
    await badge.trigger('click')
    await flushPromises()

    expect(document.body.textContent).toContain('informational')

    wrapper.unmount()
  })
})
