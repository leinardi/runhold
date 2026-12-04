/** Seg — segmented control for a small set of exclusive options, each with an optional icon. */
export interface SegProps {
  options?: any;
  value?: any;
  onChange?: any;
  ariaLabel?: any;
  /** "sm": the dense panel-toolbar size. */
  size?: 'sm';
  style?: React.CSSProperties;
}
export declare function Seg(props: SegProps): JSX.Element | null;
