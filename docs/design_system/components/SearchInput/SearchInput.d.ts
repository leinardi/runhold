/** SearchInput — shared filter-bar search input — one look for filtering every list view (Workloads / Containers / Resources / Nodes). */
export interface SearchInputProps {
  value?: any;
  onChange?: any;
  placeholder?: any;
  width?: any; // default 240
  disabled?: boolean;
  /** Trailing read-out, e.g. a match count. */
  meta?: React.ReactNode;
}
export declare function SearchInput(props: SearchInputProps): JSX.Element | null;
