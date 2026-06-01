/*
 * This file is part of DriftLock.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * DriftLock is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * DriftLock is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with DriftLock.  If not, see <http://www.gnu.org/licenses/>.
 */

/* Icon — renders a Lucide glyph as an inline SVG, React-safe.
   Usage: <Icon name="refresh-cw" size={16} /> */
const { useRef: _useRefIcon, useEffect: _useEffectIcon } = React;

function _toPascal(name) {
  return name.split(/[-_]/).map(s => s.charAt(0).toUpperCase() + s.slice(1)).join("");
}

function Icon({ name, size = 16, stroke = 1.75, className, style }) {
  const ref = _useRefIcon(null);
  _useEffectIcon(() => {
    const host = ref.current;
    if (!host || !window.lucide) return;
    const node = lucide.icons[_toPascal(name)];
    host.innerHTML = "";
    if (!node) return;
    const svg = lucide.createElement(node);
    svg.setAttribute("width", size);
    svg.setAttribute("height", size);
    svg.setAttribute("stroke-width", stroke);
    host.appendChild(svg);
  }, [name, size, stroke]);
  return (
      <span
          ref={ref}
          className={className}
          style={{ display: "inline-flex", alignItems: "center", justifyContent: "center", lineHeight: 0, ...style }}
      />
  );
}

Object.assign(window, { Icon });
