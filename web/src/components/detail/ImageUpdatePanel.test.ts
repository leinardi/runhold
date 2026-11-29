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
import { describe, expect, it } from 'vitest'
import ImageUpdatePanel from './ImageUpdatePanel.vue'
import { mountWithI18n } from '@/test/mount'

const RUNNING = 'sha256:' + 'a'.repeat(64)
const REMOTE = 'sha256:' + 'b'.repeat(64)

function mountPanel(props: Record<string, unknown>) {
  return mountWithI18n(ImageUpdatePanel, {
    props: { imageRefs: ['traefik:3'], runningDigest: RUNNING, refresh: { disabled: false }, ...props },
  })
}

describe('ImageUpdatePanel', () => {
  // The remote digest is what a refresh would move to, so it is shown only when there is one to
  // move to: beside a current digest it would read as a pending change.
  it('shows the remote digest and the in-card refresh only when an update is available', async () => {
    const available = mountPanel({ updateState: 'update-available', remoteDigest: REMOTE })

    expect(available.findAll('.digline .tag').map(tag => tag.text())).toEqual(['Declared', 'Running', 'Remote'])
    expect(available.find('.um').text()).toBe('Digest refresh available · same reference, new digest. Runhold can apply this.')
    const button = available.findAll('button').find(b => b.text() === 'Refresh digest')!
    await button.trigger('click')
    expect(available.emitted('refresh')).toHaveLength(1)

    const current = mountPanel({ updateState: 'current', remoteDigest: RUNNING })

    expect(current.findAll('.digline .tag').map(tag => tag.text())).toEqual(['Declared', 'Running'])
    expect(current.findAll('button').some(b => b.text() === 'Refresh digest')).toBe(false)
  })

  it('refuses the in-card refresh with the action bar reason', () => {
    const wrapper = mountPanel({
      updateState: 'update-available',
      refresh: { disabled: true, reason: 'Agent offline — runtime actions disabled' },
    })
    const button = wrapper.findAll('button').find(b => b.text() === 'Refresh digest')!

    expect(button.attributes('aria-disabled')).toBe('true')
    expect(wrapper.find('[role="tooltip"]').text()).toBe('Agent offline — runtime actions disabled')
  })

  it('ends with the server sentence when a digest refresh is unavailable', () => {
    const wrapper = mountPanel({ updateState: 'monitor', refreshUnavailable: 'Unavailable — nothing declares a standalone container' })

    expect(wrapper.find('.um').text()).toBe('Runhold observes this workload but will not act on it.')
    expect(wrapper.find('.spec-note').text()).toBe('Unavailable — nothing declares a standalone container')
  })

  // QA-192: a standalone container with an update read "… Runhold can apply this" beside the reason
  // nothing can, and the reason printed twice (the in-card button's tip and the note).
  it('offers no refresh, and says why once, when nothing can apply the update', () => {
    const reason = 'Unavailable — nothing declares a standalone container'
    const wrapper = mountPanel({ updateState: 'update-available', refreshUnavailable: reason, refresh: { disabled: true, reason } })

    expect(wrapper.find('.um').text()).toBe('Same reference, new digest published.')
    expect(wrapper.findAll('button').some(b => b.text() === 'Refresh digest')).toBe(false)
    expect(wrapper.text().split(reason)).toHaveLength(2)
  })

  it('says a registry failure in its own words, not as a missing state', () => {
    expect(mountPanel({ updateState: 'auth-failed', reason: null }).find('.um').text())
      .toBe('Couldn\'t authenticate to the registry to check for updates.')
    expect(mountPanel({ updateState: 'auth-failed', reason: 'denied: token expired' }).find('.um').text())
      .toBe('denied: token expired')
  })

  it('numbers the references of instances that disagree', () => {
    const wrapper = mountPanel({ imageRefs: ['nginx:1.26', 'nginx:1.27'], runningDigest: null })

    expect(wrapper.findAll('.digline .tag').map(tag => tag.text())).toEqual(['Image 1 of 2', 'Image 2 of 2'])
  })

  // QA-100: with no task running the digest is the service spec's, so it is not called Running.
  it('labels the digest Spec when it comes from the service spec, Running otherwise', () => {
    expect(mountPanel({ updateState: 'current', digestSource: 'spec' }).findAll('.digline .tag').map(tag => tag.text()))
      .toEqual(['Declared', 'Spec'])
    expect(mountPanel({ updateState: 'current', digestSource: 'running' }).findAll('.digline .tag').map(tag => tag.text()))
      .toEqual(['Declared', 'Running'])
  })
})
