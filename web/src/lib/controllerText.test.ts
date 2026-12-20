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
import { appT } from '@/test/i18n'
import { inLocale } from '@/test/inLocale'
import { controllerText } from './controllerText'
import { failureClassLabel, registryStateText } from './registryFailure'

describe('controllerText', () => {
  it('shows the controller\'s sentence in English, and only there', () => {
    expect(controllerText('no credential for ghcr.io', 'No credential')).toEqual({ text: 'no credential for ghcr.io' })
    expect(inLocale('it', () => controllerText('no credential for ghcr.io', 'Nessuna credenziale')))
      .toEqual({ text: 'Nessuna credenziale', original: 'no credential for ghcr.io' })
  })

  it('shows the console\'s words when the controller gave none', () => {
    expect(controllerText(null, 'No credential')).toEqual({ text: 'No credential' })
    expect(controllerText('', 'No credential')).toEqual({ text: 'No credential' })
  })
})

describe('registry failures', () => {
  it('words each class, and shows one this build does not know as it came', () => {
    expect(failureClassLabel(appT, 'auth')).toBe('Auth failed')
    expect(failureClassLabel(appT, 'brand_new' as never)).toBe('brand_new')
  })

  it('explains the states a registry failure leaves, and no other', () => {
    expect(registryStateText(appT, 'forbidden')).toContain('403')
    expect(registryStateText(appT, 'manifest-mismatch')).toBe(registryStateText(appT, 'registry-error'))
    expect(registryStateText(appT, 'current')).toBeNull()
  })
})
