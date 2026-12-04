/** ConditionBadge — runtime condition badge — one badge vocabulary with the status family: same chip shape, same casing, readable labels (review 2.3, accessibility.md). */
export interface ConditionBadgeProps {
  kind?: any;
  /** Tooltip in place of the kind's own (adds the measured figure). */
  title?: string;
}
export declare function ConditionBadge(props: ConditionBadgeProps): JSX.Element | null;
