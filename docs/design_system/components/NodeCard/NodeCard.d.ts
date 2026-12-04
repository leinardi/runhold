/** NodeCard — node as a card: agent health, role, a disk-usage gauge with the reclaimable amount, and service/container counts. */
export interface NodeCardProps {
  n?: any;
  onOpenNode?: any;
  onInspect?: any;
}
export declare function NodeCard(props: NodeCardProps): JSX.Element | null;
