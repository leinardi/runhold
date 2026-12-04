/** StatusBadge — headline runtime state of a workload, task or container — always icon + text, never colour alone. */
export interface StatusBadgeProps {
  status?: any;
  pulse?: any;
}
export declare function StatusBadge(props: StatusBadgeProps): JSX.Element | null;
