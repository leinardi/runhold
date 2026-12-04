/** FilterBar — the one filter-bar shape for every list view: search, quick filter, facet chips, then sort and a shown/total count. */
export interface FilterBarProps {
  label?: any;
  children?: any;
  dirty?: any;
  onClear?: any;
  shown?: any;
  total?: any;
  unit?: any;
  sort?: any;
}
export declare function FilterBar(props: FilterBarProps): JSX.Element | null;
