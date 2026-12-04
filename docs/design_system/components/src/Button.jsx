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

/* Runhold Design System — Button.jsx
   The one definition of button markup (`.btn` + variant + size, buttons.css).
   Prop names match the BitGauge system's Button. Runhold additions: `iconSize`
   (the console sizes its glyphs per place) and the `back` variant. */

const _BTN_ICON = { sm: 14, md: 15, lg: 16 };
let _btnTip = 0;

/* Button — verb-first actions. One primary per view.
   <Button variant="primary" size="sm" icon="refresh-cw">Refresh digest</Button>
   <Button variant="back" onClick={onBack}>Workloads</Button> */
function Button({ variant = "secondary", size, icon, iconAfter, iconSize, iconOnly = false, block = false, disabled = false,
                  disabledReason, tipAlign = "center", children, className, ...rest }) {
  const [tipId] = React.useState(() => "rh-btn-tip-" + (++_btnTip));
  const back = variant === "back";
  const sz = size || (back ? "sm" : "md");
  const soft = !!disabledReason && disabled;
  const cls = ["btn", back ? "ghost" : variant, sz !== "md" && sz, back && "back", iconOnly && "icon", block && "block", className]
      .filter(Boolean).join(" ");
  const isz = iconSize || (back ? 15 : _BTN_ICON[sz] || 15);
  const lead = icon || (back ? "chevron-left" : null);
  const a11y = { "aria-disabled": soft ? "true" : undefined, "aria-describedby": soft ? tipId : undefined };
  const el = (
      <button type="button" className={cls} disabled={disabled && !soft} {...a11y} {...rest}>
        {lead ? <Icon name={lead} size={isz} /> : null}
        {iconOnly ? null : children}
        {iconAfter ? <Icon name={iconAfter} size={isz} /> : null}
      </button>
  );
  if (!soft) return el;
  return (
      <span className={"has-tip" + (tipAlign === "end" ? " tip-end" : "")}>
        {el}<span className="tip" role="tooltip" id={tipId}>{disabledReason}</span>
      </span>
  );
}

/* JumpButton — the small arrow that jumps from a row to its audit entries or
   target (`.act-jump`). Name it with `label`; `title` defaults to the label. */
function JumpButton({ label, title, icon = "arrow-up-right", onClick }) {
  return (
      <button className="act-jump" title={title || label} aria-label={label} onClick={onClick}><Icon name={icon} size={13} /></button>
  );
}

/* LinkButton — an inline text link that acts (`.dash-link`): "View all",
   "View audit entries". The trailing glyph says where it goes. */
function LinkButton({ icon = "chevron-right", children, onClick, style }) {
  return <button className="dash-link" onClick={onClick} style={style}>{children}<Icon name={icon} size={13} /></button>;
}
