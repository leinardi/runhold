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

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { useCopyId } from './useCopyId'

const toast = await vi.hoisted(async () => {
  const { toastSpies } = await import('@/test/mocks')
  return toastSpies()
})

vi.mock('@/composables/useToast', () => ({ useToast: () => toast }))

describe('useCopyId', () => {
  const writeText = vi.fn()

  beforeEach(() => {
    vi.clearAllMocks()
    vi.stubGlobal('navigator', { clipboard: { writeText } })
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('copies the value and confirms it', async () => {
    writeText.mockResolvedValue(undefined)

    await useCopyId()('svc-1', 'Copied')

    expect(writeText).toHaveBeenCalledWith('svc-1')
    expect(toast.success).toHaveBeenCalledWith('Copied')
  })

  it('reports a failed copy when the caller gives an error message', async () => {
    writeText.mockRejectedValue(new Error('denied'))

    await useCopyId()('svc-1', 'Copied', 'Could not copy')

    expect(toast.success).not.toHaveBeenCalled()
    expect(toast.error).toHaveBeenCalledWith('Could not copy')
  })

  it('lets a failed copy propagate when the caller gives no error message', async () => {
    writeText.mockRejectedValue(new Error('denied'))

    await expect(useCopyId()('svc-1', 'Copied')).rejects.toThrow('denied')

    expect(toast.success).not.toHaveBeenCalled()
    expect(toast.error).not.toHaveBeenCalled()
  })
})
