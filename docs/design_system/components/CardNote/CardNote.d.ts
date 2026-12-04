/** CardNote — the muted info line under a settings table (`.card-b.scope`). */
export interface CardNoteProps {
  /** @default "info" */
  icon?: string;
  children?: React.ReactNode;
  /** Placement only (margin). */
  style?: React.CSSProperties;
}
export declare function CardNote(props: CardNoteProps): JSX.Element;
