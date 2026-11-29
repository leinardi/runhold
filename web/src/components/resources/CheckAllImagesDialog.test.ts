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


import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import CheckAllImagesDialog from './CheckAllImagesDialog.vue'
import { mountWithQuery } from '@/test/mountQuery'

const mocks = vi.hoisted(() => ({
  apiFetch: vi.fn(),
  success: vi.fn(),
  error: vi.fn(),
}))

vi.mock('@/api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/client')>()),
  apiFetch: mocks.apiFetch,
}))

vi.mock('@/composables/useToast', () => ({
  useToast: () => ({ success: mocks.success, error: mocks.error }),
}))

function button(label: string): HTMLButtonElement {
  return [...document.querySelectorAll<HTMLButtonElement>('button')].find((b) => b.textContent?.trim() === label)!
}

// Q-3: the palette's Re-check all images is the sweep — one bodyless POST — behind a confirmation.
describe('CheckAllImagesDialog', () => {
  afterEach(() => {
    vi.clearAllMocks()
  })

  it('sends one bodyless sweep request on confirm and toasts what it found', async () => {
    const result = (imageRef: string, updateState: string, serviceId = imageRef) => ({ serviceId, serviceName: serviceId, imageRef, updateState, policySource: 'default' })
    mocks.apiFetch.mockResolvedValue({
      checked: 4, current: 1, updateAvailable: 2, authFailed: 0, pinned: 0, monitor: 0,
      results: [
        result('nginx:latest', 'update-available', 'svc-1'),
        result('nginx:latest', 'update-available', 'svc-2'),
        result('redis:7', 'current'),
        result('registry.internal/app:1', 'registry-error'),
      ],
    })
    const wrapper = mountWithQuery(CheckAllImagesDialog, { props: { open: true }, attach: true })
    await flushPromises()

    button('Re-check images').click()
    await flushPromises()

    expect(mocks.apiFetch).toHaveBeenCalledOnce()
    expect(mocks.apiFetch).toHaveBeenCalledWith('/api/images/check', { method: 'POST' })
    expect(mocks.success).toHaveBeenCalledWith('Checked 3 images: 1 with an update, 1 failed')
    expect(wrapper.emitted('close')).toHaveLength(1)
    wrapper.unmount()
  })

  it('sends nothing when cancelled', async () => {
    const wrapper = mountWithQuery(CheckAllImagesDialog, { props: { open: true }, attach: true })
    await flushPromises()

    button('Cancel').click()
    await flushPromises()

    expect(mocks.apiFetch).not.toHaveBeenCalled()
    expect(wrapper.emitted('close')).toHaveLength(1)
    wrapper.unmount()
  })

  it('says the check did not run when the request fails', async () => {
    mocks.apiFetch.mockRejectedValue(new Error(''))
    const wrapper = mountWithQuery(CheckAllImagesDialog, { props: { open: true }, attach: true })
    await flushPromises()

    button('Re-check images').click()
    await flushPromises()

    expect(mocks.error).toHaveBeenCalledWith('The image check did not run')
    wrapper.unmount()
  })
})
