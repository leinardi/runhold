/** BlockedBtn — a disabled button that explains why, with the reason in a tooltip on hover and keyboard focus. */
export interface BlockedBtnProps {
  className?: any; // default "btn secondary"
  icon?: any;
  iconSize?: any; // default 15
  label?: any;
  ariaLabel?: any;
  reason?: any;
  tipEnd?: any;
}
export declare function BlockedBtn(props: BlockedBtnProps): JSX.Element | null;
