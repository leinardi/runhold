/**
 * Card — surface-2, hairline border, radius-lg (`.card`, surfaces.css), with an optional header row.
 * Prop names match the BitGauge system's Card. Runhold additions: `meta` and `compact`.
 * The title renders as a span unless `headingLevel` is given. `style` / `className` are for placement only.
 * @startingPoint section="Layout" subtitle="Card with header, icon and a table" viewport="700x260"
 */
export interface CardProps {
  title?: React.ReactNode;
  /** Header glyph (fg-subtle). */
  icon?: string;
  /** Right-aligned header actions. */
  actions?: React.ReactNode;
  /** Right-aligned muted caption in the header ("3 workloads · 7 containers"). */
  meta?: React.ReactNode;
  /** Wrap children in the 16 px body padding (`.card-b`). @default true */
  padded?: boolean;
  /** Tighter vertical body padding (a timeline). @default false */
  compact?: boolean;
  /** Clip children to the radius. Turn off when a popup must escape. @default true */
  clip?: boolean;
  /** Element, e.g. "section". @default "div" */
  as?: string;
  /** Render the title as h1–h6 instead of a span. */
  headingLevel?: 1 | 2 | 3 | 4 | 5 | 6;
  label?: string;
  labelledBy?: string;
  titleId?: string;
  className?: string;
  style?: React.CSSProperties;
  children?: React.ReactNode;
}
export declare function Card(props: CardProps): JSX.Element;
