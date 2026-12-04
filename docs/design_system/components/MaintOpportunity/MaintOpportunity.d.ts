/** MaintOpportunity — an available maintenance action on the Dashboard (an opportunity, not a problem). */
export interface MaintOpportunityProps {
  icon: string;
  /** @default "neutral" */
  tone?: 'info' | 'neutral';
  title: React.ReactNode;
  detail: React.ReactNode;
  /** The row's Button. */
  actions?: React.ReactNode;
}
export declare function MaintOpportunity(props: MaintOpportunityProps): JSX.Element;
