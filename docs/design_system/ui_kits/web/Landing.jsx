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

/* DriftLock open-source site — single-file React landing */
const { useRef, useEffect, useState } = React;

function _toPascalW(n) {
  return n.split(/[-_]/).map(s => s[0].toUpperCase() + s.slice(1)).join("");
}

function Icon({ name, size = 16, stroke = 1.75, style }) {
  const ref = useRef(null);
  useEffect(() => {
    const h = ref.current;
    if (!h || !window.lucide) return;
    const node = lucide.icons[_toPascalW(name)];
    h.innerHTML = "";
    if (!node) return;
    const svg = lucide.createElement(node);
    svg.setAttribute("width", size);
    svg.setAttribute("height", size);
    svg.setAttribute("stroke-width", stroke);
    h.appendChild(svg);
  }, [name, size]);
  return <span ref={ref} style={{ display: "inline-flex", alignItems: "center", lineHeight: 0, ...style }} />;
}

function Nav() {
  return (
      <nav className="nav">
        <div className="wrap inner">
          <a className="brand" href="#top"><img src="../../assets/logomark.svg" alt="" /><span className="wm">Drift<b>Lock</b></span></a>
          <div className="links">
            <a href="#features">Features</a>
            <a href="#scope">What it is</a>
            <a href="#">Docs</a>
            <a href="#">Changelog</a>
          </div>
          <div className="right">
            <span className="verbadge">v0.4.2</span>
            <a className="gh-star" href="#"><Icon name="github" size={15} /> Star <span className="n">2.1k</span></a>
            <a className="btn primary sm" href="#">Read the docs</a>
          </div>
        </div>
      </nav>
  );
}

function Hero() {
  const [copied, setCopied] = useState(false);
  const cmd = "docker run -d ghcr.io/driftlock/console";
  const copy = () => {
    navigator.clipboard?.writeText(cmd);
    setCopied(true);
    setTimeout(() => setCopied(false), 1600);
  };
  return (
      <header className="hero wrap" id="top">
        <span className="eyebrow"><Icon name="boxes" size={14} /> Open source · Docker Swarm &amp; Compose</span>
        <h1>A calm <span className="accent">control room</span> for container runtime ops</h1>
        <p className="lede">
          DriftLock is an IaC-safe runtime console. Observe what's actually running across your swarm,
          catch digest drift, and take safe, auditable actions — without ever touching your declared state.
        </p>
        <div className="cta">
          <a className="btn primary" href="#"><Icon name="book-open" size={16} /> Get started</a>
          <a className="btn ghost" href="#"><Icon name="github" size={16} /> View on GitHub</a>
        </div>
        <div className="install">
          <span className="pr">$</span>
          <span className="cmd">{cmd}</span>
          <button className="copy" onClick={copy} title="Copy"><Icon name={copied ? "check" : "copy"} size={15} /></button>
        </div>
        <ProductPreview />
      </header>
  );
}

function ProductPreview() {
  const rows = [
    { nm: "api", img: "nginx:1.27-alpine", drift: false },
    { nm: "worker", img: "app/worker:2.4", drift: true },
    { nm: "db", img: "postgres:16.2", drift: false },
    { nm: "gateway", img: "traefik:3.0", drift: true }
  ];
  return (
      <div className="preview">
        <div className="chrome">
          <span className="dot" /><span className="dot" /><span className="dot" />
          <span className="url">console.driftlock.local / workloads</span>
        </div>
        <div className="shotbox">
          <div className="cprev">
            <div className="side">
              <div className="b"><img src="../../assets/logomark.svg" alt="" style={{ width: 20, height: 20 }} />Drift<b>Lock</b></div>
              <div className="ni"><Icon name="layout-dashboard" size={16} />Dashboard</div>
              <div className="ni on"><Icon name="boxes" size={16} />Workloads</div>
              <div className="ni"><Icon name="box" size={16} />Containers</div>
              <div className="ni"><Icon name="server" size={16} />Nodes</div>
              <div className="ni"><Icon name="calendar-clock" size={16} />Maintenance</div>
              <div className="ni"><Icon name="history" size={16} />Activity</div>
            </div>
            <div className="body">
              <h4>Workloads</h4>
              {rows.map((r) => (
                  <div className="trow" key={r.nm}>
                    <span className="nm">{r.nm}</span>
                    <span className="img">{r.img}</span>
                    <span className="st">
                  <span className="sbadgep ok"><Icon name="circle-check" size={12} />Running</span>
                      {r.drift && <span className="driftp"><Icon name="git-compare" size={12} />Digest drift</span>}
                </span>
                  </div>
              ))}
            </div>
          </div>
        </div>
      </div>
  );
}

const FEATURES = [
  {
    icon: "server",
    t: "Observe across nodes",
    d: "Inspect services, tasks, and containers across every Swarm node from one calm view. Multi-node is first-class."
  },
  {
    icon: "git-compare",
    t: "Digest-aware refresh",
    d: "Refresh an image only when the same declared reference resolves to a newer digest. A refresh, never a version upgrade."
  },
  {
    icon: "shield-check",
    t: "Safe, auditable actions",
    d: "Restarts, removals, and prunes are explicit, scoped, and recorded. Every action names its blast radius first."
  },
  {
    icon: "terminal-square",
    t: "Logs &amp; terminals in context",
    d: "Open a live log stream or a shell session for any task without leaving the service you're inspecting."
  },
  {
    icon: "calendar-clock",
    t: "Scheduled maintenance",
    d: "Run image checks and Docker prune on a schedule, with run reports — or trigger them on demand."
  },
  {
    icon: "arrow-up-circle",
    t: "Release awareness",
    d: "See when a newer major or minor version exists upstream. Informational only — you adopt it through your IaC."
  }
];

function Features() {
  return (
      <section className="section" id="features">
        <div className="wrap">
          <div className="head">
            <div className="eyebrow2">Built for operators</div>
            <h2>Observability and safe actions, together</h2>
            <p>Most tools split "look at it" from "do something about it." DriftLock blends them — so you understand runtime state and act on it from
              the same place.</p>
          </div>
          <div className="feat-grid">
            {FEATURES.map((f) => (
                <div className="feat" key={f.t}>
                  <div className="ic"><Icon name={f.icon} size={19} /></div>
                  <h3 dangerouslySetInnerHTML={{ __html: f.t }} />
                  <p dangerouslySetInnerHTML={{ __html: f.d }} />
                </div>
            ))}
          </div>
        </div>
      </section>
  );
}

const IS = [
  "Observes the real runtime state of your cluster",
  "Restarts and removes runtime resources, safely",
  "Refreshes images to a newer digest of the same reference",
  "Surfaces drift, failures, and new-release awareness"
];
const ISNOT = [
  "Authors or edits your Compose files",
  "Creates or manages stacks and services",
  "Performs semantic version upgrades on its own",
  "Replaces your Infrastructure-as-Code pipeline"
];

function Scope() {
  return (
      <section className="section alt" id="scope">
        <div className="wrap">
          <div className="head">
            <div className="eyebrow2">Honest by design</div>
            <h2>What DriftLock is — and isn't</h2>
            <p>Infrastructure as Code stays the source of truth. DriftLock manages runtime state; it never authors deployments.</p>
          </div>
          <div className="notlist">
            <div>
              {IS.map((t) => (
                  <div className="notrow is" key={t}><span className="x"><Icon name="circle-check" size={17} /></span>
                    <div className="t">{t}</div>
                  </div>
              ))}
            </div>
            <div>
              {ISNOT.map((t) => (
                  <div className="notrow isnot" key={t}><span className="x"><Icon name="circle-x" size={17} /></span>
                    <div className="t">{t}</div>
                  </div>
              ))}
            </div>
          </div>
        </div>
      </section>
  );
}

function Footer() {
  return (
      <footer className="footer">
        <div className="wrap">
          <div className="row">
            <a className="brand" href="#top"><img src="../../assets/logomark.svg" alt="" /><span className="wm">Drift<b>Lock</b></span></a>
            <div className="meta">
              <a href="#">Docs</a><a href="#">GitHub</a><a href="#">Changelog</a><a href="#">Community</a>
            </div>
          </div>
          <div className="legal">
            <span className="lic">GPLv3</span>
            <span>Open source · built for operators who run on Docker Swarm &amp; Compose.</span>
          </div>
        </div>
      </footer>
  );
}

function Site() {
  return (
      <React.Fragment>
        <div className="bg-wash" />
        <div className="page">
          <Nav />
          <Hero />
          <Features />
          <Scope />
          <Footer />
        </div>
      </React.Fragment>
  );
}

ReactDOM.createRoot(document.getElementById("root")).render(<Site />);
