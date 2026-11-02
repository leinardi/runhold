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
import SettingsMaintenanceSection from './SettingsMaintenanceSection.vue'
import { mountWithI18n } from '@/test/mount'

describe('SettingsMaintenanceSection', () => {
  // QA-95: jobs stay file-defined, so the section promises no job editor.
  it('says jobs are file-defined and promises no editor', () => {
    const text = mountWithI18n(SettingsMaintenanceSection).text()

    expect(text).toContain('File-defined configuration')
    expect(text).not.toMatch(/editor|future release/i)
  })
})
