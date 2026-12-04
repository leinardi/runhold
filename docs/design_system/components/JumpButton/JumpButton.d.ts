/** JumpButton — the small arrow at the end of a row that jumps to its audit entries or target (`.act-jump`). */
export interface JumpButtonProps {
  /** Accessible name, e.g. "View audit entries for this run of prune-weekly". */
  label: string;
  /** Tooltip. @default label */
  title?: string;
  /** @default "arrow-up-right" */
  icon?: string;
  onClick?: () => void;
}
export declare function JumpButton(props: JumpButtonProps): JSX.Element;
