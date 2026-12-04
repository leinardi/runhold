/** Copyable — copy affordance — a real button in the tab order (review 3.5): announced label, copies the FULL value (never a truncated display string — §7.2), and confirms with a glyph swap + polite live region. */
export interface CopyableProps {
  text?: any;
  value?: any;
  what?: any;
}
export declare function Copyable(props: CopyableProps): JSX.Element | null;
