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

import { useI18n } from 'vue-i18n'

import type { AuditEvent } from '@/api/audit'
import { auditDetailText, auditOutcomePhrase } from '@/lib/auditOutcome'

/**
 * useAuditDetailText binds the Activity detail formatter to the live translator.
 *
 * The formatting itself lives in `lib/auditOutcome.ts`, as a pure mapping from an event to the
 * sentence its Detail column shows: it is a long explicit switch — @intlify/vue-i18n/no-dynamic-keys
 * is an error here, so no key may be interpolated — and that is worth testing directly rather than
 * through a component. The Activity column and the node events card both call this, so one event
 * reads the same wherever it is listed.
 */
export function useAuditDetailText(): (event: AuditEvent) => string {
  const { t } = useI18n()

  return (event: AuditEvent): string => auditDetailText(t, event)
}

/**
 * useAuditEventSummary says what an event did, in words, for a surface with room for one phrase: the
 * outcome phrase Activity's Detail column shows, else the error it reported, else its action name.
 *
 * A detail-page list has no Action column beside it, so the bare target-type rung of the Detail
 * chain would read as a raw key there (QA-100), and the action name is the better last resort.
 */
export function useAuditEventSummary(): (event: AuditEvent) => string {
  const { t } = useI18n()

  return (event: AuditEvent): string =>
    auditOutcomePhrase(t, event.outcome, event.result) || event.errorDetails || event.action
}
