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

/**
 * A text the controller wrote in English, as the console shows it when a code beside it says the
 * same thing. The controller's sentence is the more specific one, so an English console shows it;
 * any other language shows its own words for the code and keeps the original for the hover.
 */
export function controllerText(original: string | null | undefined, translated: string): { text: string, original?: string } {
  if (!original) return { text: translated }

  return i18n.global.locale.value === 'en' ? { text: original } : { text: translated, original }
}
