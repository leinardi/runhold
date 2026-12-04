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

/* Runhold Design System — IconButton.jsx
   Square, borderless top-bar / panel-header control (`.icon-btn`, polish.css). */

/* IconButton — an icon-only control with an accessible name.
   <IconButton icon="x" label="Close panel" onClick={onClose} /> */
function IconButton({ icon, size = 16, iconClassName, label, className, children, ...rest }) {
  return (
      <button className={"icon-btn" + (className ? " " + className : "")} aria-label={label} {...rest}>
        {icon ? <Icon name={icon} size={size} className={iconClassName} /> : null}{children}
      </button>
  );
}
