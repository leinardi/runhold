/** WorkloadCard — the primary workload unit: status and condition badges, image, update outcome, release, placement and quick actions, in a card that reflows in a grid. */
export interface WorkloadCardProps {
  w?: any;
  onOpenWorkload?: any;
  [handler: string]: any;
}
export declare function WorkloadCard(props: WorkloadCardProps): JSX.Element | null;
