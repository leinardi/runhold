/** UpdateBadge — image/update policy outcome, never a bare "update available"; its tooltip states what Runhold will or won't do. */
export interface UpdateBadgeProps {
  update?: any;
  from?: any;
  to?: any;
  stale?: any;
  compact?: any;
}
export declare function UpdateBadge(props: UpdateBadgeProps): JSX.Element | null;
