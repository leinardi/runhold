/** FilterChip — facet chip with a value menu; shows the facet name while unset and the chosen value once set. */
export interface FilterChipProps {
  label?: any;
  value?: any; // default "all"
  options?: any;
  onChange?: any;
  allLabel?: any;
}
export declare function FilterChip(props: FilterChipProps): JSX.Element | null;
