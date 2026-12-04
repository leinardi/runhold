/** NodeChip — the node a resource runs on (`.nodechip`); a button that opens the node when `onClick` is given. */
export interface NodeChipProps {
  node: string;
  onClick?: () => void;
  /** Adds the agent-offline glyph (clickable chips only). */
  offline?: boolean;
}
export declare function NodeChip(props: NodeChipProps): JSX.Element;
