/** ActivityRows — the audit/event rows shared by the Dashboard stream and the Activity log. */
export interface ActivityRowsProps {
  rows: Array<{ t: string; rel: string; actor: string; action: string; target: string; detail: string; result: string }>;
  /** Dashboard stream: no jump column. */
  compact?: boolean;
  onNav?: (view: string) => void;
  /** Resolves a row's target to { label, ... } for the jump button, or null when it has no detail route. */
  resolveTarget?: (row: any) => { label: string } | null;
  onOpenTarget?: (dest: any) => void;
}
export declare function ActivityRows(props: ActivityRowsProps): JSX.Element;
