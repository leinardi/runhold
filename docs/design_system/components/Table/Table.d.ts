/**
 * Table — the one definition of `.tbl` markup: condensed caps heads, mono numeric columns, row links, flip to cards.
 * Prop names match the BitGauge system's Table. Runhold additions: `wrap` / `wrapStyle` (the scroll container
 * that pins the actions column) and `after` (a row rendered under a row: an expansion, an error disclosure).
 * Sortable columns render Runhold's `.sortable` / `.th-sort` header (arrow glyphs).
 * @startingPoint section="Layout" subtitle="Data table with a sortable column and row links" viewport="900x260"
 */
export interface TableColumn<R = any> {
  key?: string | number;
  /** Header text; also the cell's data-label in the `flip` card list. */
  label?: string;
  /** Header content in place of `label` (no data-label on the cells); null for an empty header. */
  head?: React.ReactNode;
  /** Attributes for the <th>: className, style, aria-label. */
  headProps?: React.ThHTMLAttributes<HTMLTableCellElement>;
  /** Makes the header a sort button and sets aria-sort. */
  sort?: 'none' | 'ascending' | 'descending';
  /** Right-aligned tabular column. */
  num?: boolean;
  width?: number | string;
  /** Cell content. @default row[key] */
  render?: (row: R, index: number) => React.ReactNode;
  /** Attributes for the cell: className, style, data-label, onClick. */
  cellProps?: (row: R, index: number) => React.TdHTMLAttributes<HTMLTableCellElement>;
  /** The cell is a <th scope="row">. */
  rowHeader?: boolean;
}
export interface TableGroup<R = any> {
  key?: string | number;
  label: React.ReactNode;
  headProps?: React.ThHTMLAttributes<HTMLTableCellElement>;
  rows: R[];
}
export interface TableProps<R = any> {
  columns: TableColumn<R>[];
  rows?: R[];
  groups?: TableGroup<R>[];
  /** Row ids (row.id or index) shown with the selected tint. */
  selected?: Array<string | number>;
  onRowClick?: (row: R) => void;
  /** A sortable header was pressed. */
  onSort?: (column: TableColumn<R>) => void;
  /** Attributes for each <tr> (className, role, tabIndex, handlers); `key` sets the React key. */
  rowProps?: (row: R, index: number) => React.HTMLAttributes<HTMLTableRowElement> & { key?: React.Key };
  /** A row rendered after each row (return null for none). */
  after?: (row: R, index: number) => React.ReactNode;
  label?: string;
  fixed?: boolean;
  /** Becomes a card list on phones. */
  flip?: boolean;
  /** Put the table in its horizontal-scroll `.tbl-wrap`. @default false */
  wrap?: boolean;
  wrapStyle?: React.CSSProperties;
  className?: string;
  style?: React.CSSProperties;
}
export declare function Table(props: TableProps): JSX.Element;
