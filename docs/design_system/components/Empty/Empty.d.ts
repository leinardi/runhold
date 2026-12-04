/** Empty — empty state — invites the next action, never implies Runhold authors IaC. */
export interface EmptyProps {
  icon?: any; // default "inbox"
  title?: any;
  body?: any;
  cta?: any;
  onCta?: any;
  ctaIcon?: string; // glyph on the CTA button
  /** "warn" | "danger" tints the glyph tile. */
  tone?: 'warn' | 'danger';
  /** No card around it (inside a panel that is already a surface). */
  plain?: boolean;
  /** Follows the body: a probe list, a recovery form. */
  children?: React.ReactNode;
}
export declare function Empty(props: EmptyProps): JSX.Element | null;
