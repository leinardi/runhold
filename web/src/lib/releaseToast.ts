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

import { toast } from 'vue-sonner'

import { i18n } from '@/i18n'

// What the toast says, from either of the two places a newer release is announced: the controller's
// own summary (a `notification.ui` event, already worded for an operator) or a reference and tag a
// surface already holds.
export interface ReleaseToastDetail {
  summary?: string
  imageRef?: string
  tag?: string
}

// showReleaseToast announces a newer release and nothing more.
//
// Violet (the `release` class on the shared `.toast` tokens) rather than a success or a warning:
// the toast reports something that exists elsewhere, which Runhold will not adopt — a success would
// imply it did, a warning that something is wrong. The body says so outright, because a toast about
// a new version is exactly where an operator expects an "apply it" button that will never be there.
//
// The i18n instance is read directly rather than through useI18n: the event-stream caller is not a
// component, and there is one locale instance for the app either way.
export function showReleaseToast(detail: ReleaseToastDetail): void {
  // Named `t` like everywhere else in the app: the i18n tooling reads that call shape.
  const t = i18n.global.t

  const description = detail.summary
    ?? (detail.imageRef && detail.tag
      ? t('toast.release.body', { ref: detail.imageRef, tag: detail.tag })
      : undefined)

  toast(t('toast.release.title'), {
    class: 'release',
    description,
  })
}
