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

import { i18n } from '@/i18n'
import { classifyFailure, type FailureClass } from '@/lib/responseClass'

export class ApiError extends Error {
  /**
   * failure is what the response meant for the console's connection state. The client passes the
   * class it took from the real body; an error built anywhere else carries an envelope by
   * construction, so the default classifies exactly that.
   */
  public readonly failure: FailureClass

  constructor(
    public readonly status: number,
    public readonly code: string,
    message: string,
    public readonly operationId?: string,
    failure?: FailureClass,
    /** The scheme of the response's WWW-Authenticate challenge, when it carried one. */
    public readonly challenge?: string,
  ) {
    super(message)
    this.name = 'ApiError'
    this.failure = failure ?? classifyFailure(status, { code, message })
  }
}

export function errorMessage(err: unknown, fallback: string): string {
  // The role refusal in the console's words, not the API's "insufficient permissions" (QA-156): a
  // console whose identity was demoted under it learns why its action was refused.
  if (err instanceof ApiError && err.status === 403 && err.code === 'forbidden') {
    return i18n.global.t('common.roleRefused')
  }
  if (err instanceof Error && err.message) {
    return err.message
  }
  return fallback
}

/** A 404 from the API: the object a detail page names is gone, not merely unreadable just now. */
export function isNotFoundError(err: unknown): boolean {
  return err instanceof ApiError && err.status === 404
}
