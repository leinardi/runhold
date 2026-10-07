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
import { flushPromises } from '@vue/test-utils'
import ActivityExportMenu from './ActivityExportMenu.vue'
import { DropdownMenuItem } from '@/components/ui/dropdown-menu'
import { mountWithI18n } from '@/test/mount'

const mocks = vi.hoisted(() => ({
  exportAuditEvents: vi.fn(),
  saveFile: vi.fn(),
  toastError: vi.fn(),
}))

vi.mock('@/api/audit', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/audit')>()),
  exportAuditEvents: mocks.exportAuditEvents,
}))

vi.mock('@/lib/download', () => ({ saveFile: mocks.saveFile }))

vi.mock('@/composables/useToast', () => ({
  useToast: () => ({ error: mocks.toastError, success: vi.fn() }),
}))

vi.mock('reka-ui', async (importOriginal) => {
  const actual = await importOriginal<typeof import('reka-ui')>()
  const { passThrough } = await import('@/test/stubs')
  return {
    ...actual,
    DropdownMenuRoot: passThrough,
    DropdownMenuTrigger: passThrough,
    DropdownMenuPortal: passThrough,
    DropdownMenuContent: passThrough,
    DropdownMenuItem: passThrough,
  }
})

describe('ActivityExportMenu', () => {
  beforeEach(() => {
    mocks.exportAuditEvents.mockReset()
    mocks.saveFile.mockReset()
    mocks.toastError.mockReset()
  })

  // The file is what the page is filtered to, not what it has loaded: the filters go to the export
  // endpoint and the download keeps the name the server gave it.
  it.each([[0, 'csv'], [1, 'ndjson']] as const)('exports the filtered log as item %i does: %s', async (item, format) => {
    const blob = new Blob(['x'])
    mocks.exportAuditEvents.mockResolvedValue({ blob, filename: `runhold-audit-1.${format}` })
    const filters = { actor: 'alice', limit: 20 }

    const wrapper = mountWithI18n(ActivityExportMenu, { props: { filters } })
    const items = wrapper.findAllComponents(DropdownMenuItem)
    expect(items.map((i) => i.text())).toEqual(['Export as CSV', 'Export as NDJSON'])

    items[item]!.vm.$emit('select', new Event('select'))
    await flushPromises()

    expect(mocks.exportAuditEvents).toHaveBeenCalledWith(filters, format)
    expect(mocks.saveFile).toHaveBeenCalledWith(blob, `runhold-audit-1.${format}`)
  })

  it('says so when the export fails', async () => {
    mocks.exportAuditEvents.mockRejectedValue(new Error(''))

    const wrapper = mountWithI18n(ActivityExportMenu, { props: { filters: {} } })
    wrapper.findAllComponents(DropdownMenuItem)[0]!.vm.$emit('select', new Event('select'))
    await flushPromises()

    expect(mocks.saveFile).not.toHaveBeenCalled()
    expect(mocks.toastError).toHaveBeenCalledWith('Could not export the activity log.')
  })
})
