/**
 * Button — verb-first actions, the one definition of `.btn` markup (buttons.css). One primary per view.
 * Prop names match the BitGauge system's Button. Runhold additions: `iconSize` and the `back` variant.
 * `disabledReason` keeps the button focusable (aria-disabled) and shows the reason in a tooltip.
 * @startingPoint section="Actions" subtitle="Primary / secondary / ghost / danger, back link" viewport="700x160"
 */
export interface ButtonProps extends React.ButtonHTMLAttributes<HTMLButtonElement> {
  /** "back" is the small ghost link above a detail page (leading chevron-left). @default "secondary" */
  variant?: 'primary' | 'secondary' | 'ghost' | 'danger' | 'danger-solid' | 'back';
  /** sm 28 · md 34 · lg 38 px. @default "md" ("sm" for back) */
  size?: 'sm' | 'md' | 'lg';
  /** Leading Lucide glyph name. */
  icon?: string;
  /** Trailing glyph, e.g. "chevron-right". */
  iconAfter?: string;
  /** Glyph size in px. @default sm 14 · md 15 · lg 16 (back 15) */
  iconSize?: number;
  /** Square icon-only button (requires aria-label). */
  iconOnly?: boolean;
  /** Full width. */
  block?: boolean;
  disabled?: boolean;
  /** When disabled, keep it focusable and show this reason in a tooltip (aria-describedby). */
  disabledReason?: string;
  /** Tooltip anchor. @default "center" */
  tipAlign?: 'center' | 'end';
  children?: React.ReactNode;
}
export declare function Button(props: ButtonProps): JSX.Element;
