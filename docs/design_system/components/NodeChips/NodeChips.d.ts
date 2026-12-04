/** NodeChips — a wrapped row of clickable node chips (`.nodechips`). */
export interface NodeChipsProps {
  nodes: string[];
  /** Node names whose agent is offline. */
  offline?: string[];
  onOpen?: (node: string) => void;
}
export declare function NodeChips(props: NodeChipsProps): JSX.Element;
