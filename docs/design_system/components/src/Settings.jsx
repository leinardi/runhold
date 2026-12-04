/* Runhold Design System — Settings.jsx
   First written in the console's Settings.jsx; this file is now the source of truth (the console runs on the Runhold prototype canvas).
   Only the reusable components and the helpers they need are here. */

/* Section header: title + description on the left, optional action on the right. */
function SecHead({ title, desc, action }) {
  return (
      <div className="set-sechead">
        <div>
          <div className="h">{title}</div>
          {desc && <div className="d">{desc}</div>}</div>
        {action && <div className="right">{action}</div>}
      </div>
  );
}

/* A single labelled control row (label + help on the left, control on the right). */
function SetRow({ label, help, children }) {
  return (
      <div className="set-row">
        <div>
          <div className="set-label">{label}</div>
          {help && <div className="set-help">{help}</div>}</div>
        {children}
      </div>
  );
}

function Seg({ options, value, onChange, ariaLabel, size, style }) {
  return (
      <div className={"seg" + (size === "sm" ? " seg-sm" : "")} role="radiogroup" aria-label={ariaLabel} style={style}>
        {options.map(([v, lbl, ic]) => (
            <button key={v} role="radio" aria-checked={value === v} className={"seg-btn" + (value === v ? " on" : "")} onClick={() => onChange(v)}>
              {ic && <Icon name={ic} size={14} />}{lbl}
            </button>
        ))}
      </div>
  );
}

function Switch({ checked, onChange, label }) {
  return (
      <button role="switch" aria-checked={checked} aria-label={label} className={"switch" + (checked ? " on" : "")}
              onClick={() => onChange(!checked)}>
        <span className="knob" />
      </button>
  );
}

/* ---- In-panel empty state ------------------------------------------------- */
function SetEmpty({ icon, title, body, cta }) {
  return (
      <div className="set-empty">
        <div className="eg"><Icon name={icon} size={20} /></div>
        <div className="et">{title}</div>
        {body && <div className="em">{body}</div>}
        {cta && <button className="btn secondary sm" style={{ marginTop: "var(--space-1)" }}><Icon name="plus" size={14} />{cta}</button>}
      </div>
  );
}
