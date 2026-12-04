/** IconButton — square borderless top-bar / panel-header control (`.icon-btn`). Always name it with `label`. */
export interface IconButtonProps extends React.ButtonHTMLAttributes<HTMLButtonElement> {
  icon: string;
  /** Glyph size in px. @default 16 */
  size?: number;
  /** Class on the glyph, e.g. "spin" while refreshing. */
  iconClassName?: string;
  /** aria-label. */
  label?: string;
}
export declare function IconButton(props: IconButtonProps): JSX.Element;
