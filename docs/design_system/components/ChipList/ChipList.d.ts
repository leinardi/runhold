/** ChipList — chip list — environment-variable NAMES (values redacted) or label entries. */
export interface ChipListProps {
  items?: any;
  redacted?: any;
  empty?: any;
  kind?: any;
  /** Mono chip text (digests, ports, constraints). */
  mono?: boolean;
}
export declare function ChipList(props: ChipListProps): JSX.Element | null;
