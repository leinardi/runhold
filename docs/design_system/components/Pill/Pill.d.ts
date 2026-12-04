/** Pill — dot + label pill in one of the status families (`ok`, `warn`, `danger`, `info`, `release`, `neutral`, `offline`). */
export interface PillProps {
  variant?: any; // default "neutral"
  children?: any;
  pulse?: any;
}
export declare function Pill(props: PillProps): JSX.Element | null;
