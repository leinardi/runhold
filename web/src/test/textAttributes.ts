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
/*
 * Where this console puts text for a reader, shared by the two halves of the guard against English
 * outside the catalogs: ESLint's no-raw-text (eslint.config.ts) refuses a literal value in one of
 * these attributes, and test/hardcodedText.ts looks inside the bound ones.
 */

/** Attributes every element may carry. data-label is printed as a table cell's heading on a phone. */
const ELEMENT_ATTRIBUTES = [
  'title', 'alt', 'placeholder', 'data-label',
  'aria-label', 'aria-description', 'aria-roledescription', 'aria-valuetext',
]

/**
 * Props our own components print or announce. A new component's text prop belongs here too. One is
 * left out on purpose: `value`, which PreflightRow prints but form fields, tabs and options use for
 * a code.
 */
const COMPONENT_PROPS = [
  'label', 'hint', 'reason', 'description', 'heading', 'body', 'message', 'note', 'remedy', 'subtitle', 'sub',
  'empty', 'emptyText', 'more', 'what', 'kindNoun', 'detail', 'fallback', 'stepsTitle',
  'allLabel', 'confirmLabel', 'cancelLabel', 'ctaLabel', 'nodeLabel', 'targetLabel', 'actionLabel',
  'blockedReason', 'unknownReason', 'removalBlockedReason', 'agentLogsReason', 'runPruneDisabledReason',
  'statsNote', 'unit', 'refreshUnavailable', 'pruneErrorMsg', 'logsCapLabel', 'logsTruncatedNote', 'truncatedNote', 'rangeLabel', 'streamHeader',
]

function kebab(name: string): string {
  return name.replace(/[A-Z]/g, letter => `-${letter.toLowerCase()}`)
}

/** Every spelling a template may use for them. */
export const TEXT_ATTRIBUTES: readonly string[] = [
  ...new Set([...ELEMENT_ATTRIBUTES, ...COMPONENT_PROPS, ...COMPONENT_PROPS.map(kebab)]),
]
