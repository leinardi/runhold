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
/** A language's own name for itself, capitalised as it stands alone in a list. */
export function languageName(tag: string): string {
  // Simplified Chinese is told from Traditional by its script, not its region.
  const name = new Intl.DisplayNames([tag], { type: 'language' }).of(tag === 'zh-CN' ? 'zh-Hans' : tag) ?? tag
  return name.charAt(0).toLocaleUpperCase(tag) + name.slice(1)
}
