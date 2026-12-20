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
import type { Image } from '@/api/images'
import type { Translate } from '@/lib/translate'

/** A registry check's failure class in words. A class newer than this build reads verbatim. */
export function failureClassLabel(t: Translate, failureClass: NonNullable<Image['failureClass']>): string {
  switch (failureClass) {
    case 'auth': return t('resources.images.failure.auth')
    case 'forbidden': return t('resources.images.failure.forbidden')
    case 'not_found': return t('resources.images.failure.not_found')
    case 'rate_limited': return t('resources.images.failure.rate_limited')
    case 'tls': return t('resources.images.failure.tls')
    case 'manifest_mismatch': return t('resources.images.failure.manifest_mismatch')
    case 'transport': return t('resources.images.failure.transport')
    case 'no_credential': return t('resources.images.failure.no_credential')
    default: return failureClass
  }
}

/** What a registry failure's update state means, as a sentence; null for a state that is not one. */
export function registryStateText(t: Translate, updateState: string): string | null {
  switch (updateState) {
    case 'auth-failed': return t('badges.update.authFailed.title')
    case 'no-credential': return t('badges.update.noCredential.title')
    case 'forbidden': return t('badges.update.forbidden.title')
    case 'registry-error':
    case 'manifest-mismatch': return t('badges.update.registryError.title')
    default: return null
  }
}
