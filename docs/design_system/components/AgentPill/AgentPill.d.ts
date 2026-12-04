/** AgentPill — node-agent connectivity pill: online, degraded or offline (offline is a hollow amber dot, not red). */
export interface AgentPillProps {
  status?: any;
  pulse?: any;
}
export declare function AgentPill(props: AgentPillProps): JSX.Element | null;
