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
 * How far a dropdown menu keeps from the viewport edge, in px: --space-2. reka-ui places the menu
 * in script and takes a number, not a CSS length, so the token is restated here. Without it reka
 * clamps a menu flush against the edge (QA-127); the overflow.css max-width keeps the same margin
 * on a menu wider than the screen.
 */
export const MENU_COLLISION_PADDING = 8
