/** DashSection — a titled Dashboard region (`.dash-section`) with an optional count and "View all" link. */
export interface DashSectionProps {
  icon: string;
  title: string;
  count?: number;
  /** @default "View all" */
  moreLabel?: string;
  onMore?: () => void;
  /** aria-label. @default title */
  label?: string;
  children?: React.ReactNode;
}
export declare function DashSection(props: DashSectionProps): JSX.Element;
