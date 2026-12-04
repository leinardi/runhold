/** ReclaimBadge — marks a resource a prune would reclaim (Resources › Volumes). */
export interface ReclaimBadgeProps {
  /** @default "candidate" */
  label?: string;
}
export declare function ReclaimBadge(props: ReclaimBadgeProps): JSX.Element;
