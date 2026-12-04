/** QuickFilters — ---- Filter bar ---------------------------------------------------------- ONE bar shape for every list view, four control roles in a fixed order: 1. */
export interface QuickFiltersProps {
  label?: any; // default "Quick filter"
  value?: any;
  onChange?: any;
  options?: any;
}
export declare function QuickFilters(props: QuickFiltersProps): JSX.Element | null;
