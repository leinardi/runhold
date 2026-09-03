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

import { beforeEach, describe, expect, it, vi } from 'vitest'

const toastMock = vi.hoisted(() => vi.fn())

vi.mock('vue-sonner', () => ({ toast: toastMock }))

const { showReleaseToast } = await import('./releaseToast')

function lastCall(): [string, { class?: string; description?: string }] {
  return toastMock.mock.calls.at(-1) as [string, { class?: string; description?: string }]
}

describe('showReleaseToast', () => {
  beforeEach(() => {
    toastMock.mockReset()
  })

  // The class is what makes the toast violet, and violet is the whole signal: this reports a
  // version that exists elsewhere and will not be adopted here.
  it('announces the release under the release class', () => {
    showReleaseToast({ summary: 'nginx:1.2.3: 2.0.0 available (major)' })

    const [title, opts] = lastCall()

    expect(title).toBe('New release available · informational')
    expect(opts.class).toBe('release')
  })

  // The controller words its own notification for an operator; re-deriving it here would produce
  // two sentences about one release that agree only by coincidence.
  it('shows the controller summary verbatim when there is one', () => {
    showReleaseToast({
      summary: 'nginx:1.2.3: 2.0.0 available (major)',
      imageRef: 'nginx:1.2.3',
      tag: '2.0.0',
    })

    expect(lastCall()[1].description).toBe('nginx:1.2.3: 2.0.0 available (major)')
  })

  // The dashboard button has no summary — it has the reference and the version — and the body has
  // to say what will not happen, since a toast about a new version is where an operator expects an
  // "apply it" button that is never coming.
  it('builds the body from a reference and tag when no summary was sent', () => {
    showReleaseToast({ imageRef: 'nginx:1.2.3', tag: '2.0.0' })

    const description = lastCall()[1].description

    expect(description).toContain('nginx:1.2.3 2.0.0 was published.')
    expect(description).toContain('Runhold will not upgrade')
    expect(description).toContain('IaC')
  })

  // Half a reference is not an answer: the title alone still says a release exists, which is true,
  // and an interpolated blank would state a version nothing published.
  it.each([
    ['only a reference', { imageRef: 'nginx:1.2.3' }],
    ['only a tag', { tag: '2.0.0' }],
    ['neither', {}],
  ])('leaves the body out with %s', (_name, detail) => {
    showReleaseToast(detail)

    expect(lastCall()[1].description).toBeUndefined()
  })
})
