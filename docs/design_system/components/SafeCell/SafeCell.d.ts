/** SafeCell — three states, not two. */
export interface SafeCellProps {
  state?: 'safe' | 'in-use' | 'protected' | string;
}
export declare function SafeCell(props: SafeCellProps): JSX.Element | null;
