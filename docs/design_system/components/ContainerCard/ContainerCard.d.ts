/** ContainerCard — containers view — instance-scoped escape hatch behind Workloads. */
export interface ContainerCardProps {
  c?: any;
  wl?: any;
  stale?: any;
  onOpenContainer?: any;
  onLogs?: any;
  onTerminal?: any;
  onRestart?: any;
}
export declare function ContainerCard(props: ContainerCardProps): JSX.Element | null;
