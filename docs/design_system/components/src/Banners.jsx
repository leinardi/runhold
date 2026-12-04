/* Runhold Design System — connectivity banners.
   First written in the console's App.jsx and NodeDetail.jsx; the console
   consumes them from the bundle.

     <ConnLostBanner>      controller unreachable — danger strip under the top bar (assertive)
     <AgentOfflineBanner>  an agent is offline — warn strip under the top bar (assertive)
     <NodeOfflineBlock>    node detail: this node's agent is unreachable */

/* Connection-lost banner (assertive) — cached data stays; mutations disabled. */
function ConnLostBanner() {
  return (
      <div className="conn-lost" role="alert">
        <span className="x"><Icon name="cloud-off" size={15} /></span>
        <span>Lost connection to the controller. Reconnecting…</span>
        <RetryCountdown />
        <span className="mono"
              style={{ marginLeft: "auto", fontSize: "var(--text-caption)" }}>cached data shown · mutating actions disabled</span>
      </div>
  );
}

/* Agent-offline cluster banner (assertive) — mandated whenever an agent is offline. */
function AgentOfflineBanner({ node, onView }) {
  return (
      <div className="agent-banner" role="alert">
        <Icon name="triangle-alert" size={16} className="x" />
        <span className="msg">
          Agent on <span className="mono">{node.id}</span> is offline. Some actions are unavailable.
          <span className="faint"> Last contact: {node.lastSeen}.</span>
        </span>
        <button className="ba-link" onClick={onView}>View node<Icon name="arrow-right" size={14} /></button>
      </div>
  );
}

/* Node detail — explicit read-only block while the node's agent is offline. */
function NodeOfflineBlock({ lastSeen }) {
  return (
      <div className="block" style={{ marginBottom: "var(--space-4)" }}>
        <div className="h"><Icon name="wifi-off" size={16} />This node’s agent is unreachable.</div>
        <div className="b">
          Last contact <b>{lastSeen}</b>. Read-only inventory is shown below and may be stale —
          logs, terminal, prune, restart, and remove are unavailable on this node.
        </div>
      </div>
  );
}
