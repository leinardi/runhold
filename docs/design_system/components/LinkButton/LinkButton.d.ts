/** LinkButton — an inline text link that acts (`.dash-link`): "View all", "View audit entries". */
export interface LinkButtonProps {
  /** Trailing glyph. @default "chevron-right" */
  icon?: string;
  children?: React.ReactNode;
  onClick?: () => void;
  style?: React.CSSProperties;
}
export declare function LinkButton(props: LinkButtonProps): JSX.Element;
