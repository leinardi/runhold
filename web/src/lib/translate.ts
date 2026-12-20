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
/**
 * Translate is vue-i18n's `t`, narrowed to what the pure modules here use.
 *
 * Passed in rather than reached for, so a function that words something is a mapping from its
 * arguments to a sentence, testable without mounting anything, and one the calling component
 * re-renders when the language changes.
 */
export type Translate = (key: string, named?: Record<string, unknown>, plural?: number) => string
