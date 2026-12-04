/** ProblemRow — one actionable problem on the Dashboard; the whole row navigates to the affected resource. */
export interface ProblemRowProps {
  icon: string;
  sev: 'danger' | 'warn';
  title: React.ReactNode;
  detail: React.ReactNode;
  /** Short kind tag, e.g. "replica deficit". */
  tag: React.ReactNode;
  onClick?: () => void;
}
export declare function ProblemRow(props: ProblemRowProps): JSX.Element;
